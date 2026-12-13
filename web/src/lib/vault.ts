// The web vault as a browser of the account (P114, US-P114.2.4; US-SH3.1.1):
// it pairs with the server for a device token, opens the account's keyring with
// its master password, and opens only the vault keys that keyring wrapped for
// itself (their MAC checked here). It makes no identity of its own, waits for
// no approval and approves nobody. The console's calls (admin, teams) use the
// same device token. Clear keys live in this object's memory only; the store
// keeps the token. P108 (US-P108.3.2): item meta comes sealed ({v: 2, enc,
// folderId?}) or old and plain; both open here, in memory only (AC1, AC4).
// Every write sends it sealed (AC2), and items still plain are written back
// sealed after a pull (AC3).
import { AdminApi } from './admin.ts';
import { TeamsClient } from './teamsapi.ts';
import { Api, ApiError, ConsoleHttp, exchangePairing } from './api.ts';
import type { Fetch, KeyringRes } from './api.ts';
import { b64, b64url, utf8 } from './b64.ts';
import type { Bytes } from './b64.ts';
import {
  AccountKeyError, checkWrapMac, entryAAD, fingerprint as fingerprintOf, hasX25519, isSealedMeta,
  openKeyring, openMeta, openSecrets, seal, sealMeta, unwrapKey, vaultKey,
} from './crypto.ts';
import type { Meta, OpenedKeyring } from './crypto.ts';
import { entryOf, pullTargets, visible, writeTargets } from './entries.ts';
import type { PullTarget, RemoteRow } from './entries.ts';
import { Keyring, keyFor } from './keyring.ts';
import type { KV } from './store.ts';
import { PERSONAL_OWNER } from './types.ts';
import type { Account, KeyWrap, OwnerKind, RemoteEntry, SecretsBundle, Team } from './types.ts';

export interface VaultConfig {
  /** Where /api lives: '' for this origin. */
  apiBase: string;
  /** Where the server's connect page lives: '' for this origin. */
  melaioBase: string;
  /** This app's address: the connect page sends the one-time code back here. */
  redirect: string;
  /** Kept across reloads: the device token. */
  store: KV;
  /** This tab only: the PKCE verifier and pairing key while the connect page is open. */
  scratch: KV;
  fetch?: Fetch;
}

// connect: no token. check: the keyring is being fetched, or that failed.
// nokeyring: the account has none yet. unlock: the account's master password.
// open: the keyring is open.
export type Phase = 'connect' | 'check' | 'nokeyring' | 'unlock' | 'open';

/** 'mac': a wrap for the account whose MAC is wrong. 'nomac': a wrap without
 *  one, or one for a browser: the extension or Melaio One upgrades them. */
export type BlockReason = 'mac' | 'nomac';

/** A vault the account's keyring doesn't open here. */
export interface Blocked {
  ownerKind: OwnerKind;
  /** 'me' for the personal vault, the team's id otherwise. */
  ownerId: string;
  /** The team's name; '' for the personal vault. */
  name: string;
  reason: BlockReason;
}

// A pulled row with its meta opened; `plain` is its meta when Melaio still holds
// it unsealed (P108), so sealOldMeta can write it back as it is.
interface Opened { entry: RemoteEntry; plain?: Meta }
interface Pulled { rows: RemoteEntry[]; plain: Map<string, Meta> }

const TOKEN = 'token';
// The account the device token was paired for: a token of another account
// never serves whoever is signed in now.
const ACCOUNT_ID = 'accountId';
const DEVICE_ID = 'deviceId';
const VERIFIER = 'verifier';
const PAIR_KEY = 'pairKey';
// P105's wrapped identity of this browser: removed on the first open.
const OLD_DEVICE = 'device';
const MAX_PAGES = 50;

const ownerKey = (ownerKind: string, ownerId: string): string =>
  `${ownerKind}:${ownerKind === 'user' ? PERSONAL_OWNER : ownerId}`;

/** US-P106.6.1: what the owner's switch gets back: the team's flag as Melaio
 *  reads it after the change, or a server without the route (AC5). */
export type TeamAuto = { autoConfirm: boolean; unsupported?: undefined } | { unsupported: true; autoConfirm?: undefined };

export class WebVault {
  private readonly cfg: VaultConfig;
  /** The account's keyring as the server keeps it, sealed. Memory only. */
  private keyring: KeyringRes | null = null;
  private noKeyring = false;
  /** The opened keyring: its keys can't be exported. Memory only. */
  private opened: OpenedKeyring | null = null;
  private readonly ring = new Keyring<CryptoKey>();
  private list: RemoteEntry[] = [];
  /** P108: every live row pulled, folders included, its meta opened. Memory only. */
  private rows: RemoteEntry[] = [];
  /** P108: rows Melaio still holds with plain meta, and that meta. Memory only. */
  private plain = new Map<string, Meta>();
  private sealRuns: Promise<unknown> = Promise.resolve();
  account: Account | null = null;
  teams: Team[] = [];
  /** US-P114.2.4: the vaults the account's keyring doesn't open here. */
  blocked: Blocked[] = [];

  constructor(cfg: VaultConfig) {
    this.cfg = cfg;
    // A browser set up under P105 kept its own wrapped identity: the account's
    // master password opens the vault now, so it goes.
    cfg.store.remove(OLD_DEVICE);
  }

  get unlocked(): boolean {
    return this.opened !== null;
  }

  get entries(): RemoteEntry[] {
    return this.list;
  }

  /** US-SH3.1.1: the console's calls, with this browser's device token. */
  admin(): AdminApi {
    return new AdminApi(this.cfg.apiBase, this.token, this.cfg.fetch);
  }

  /** US-SH3.4.1: the console's team calls, with this browser's device token. */
  teamsApi(): TeamsClient {
    return new TeamsClient(this.cfg.apiBase, this.token, this.cfg.fetch);
  }

  /** US-SH3.1.1: ends the server session of this browser (the Go pages'
   *  cookie) and locks. The browser stays paired: its token isn't removed. */
  async signOut(): Promise<void> {
    await new ConsoleHttp(this.cfg.apiBase, '', this.cfg.fetch).send('/api/auth/sign-out', 'POST', '{}', true).catch(() => undefined);
    this.lock();
  }

  /** Keeps the stored device token only when it was paired for userId, the
   *  account the Go pages' session is signed in as. Otherwise (someone else
   *  signed in on this browser, or a token stored before its account was
   *  kept) it is forgotten and the browser connects again: the server takes a
   *  bearer token before the cookie, so a kept token would act as its own
   *  account for whoever signed in next. */
  bindSession(userId: string): void {
    if (!this.token) return;
    if (this.cfg.store.get(ACCOUNT_ID) !== userId) this.reset();
  }

  private get token(): string {
    return this.cfg.store.get(TOKEN) ?? '';
  }

  phase(): Phase {
    if (!this.token) return 'connect';
    if (this.opened) return 'open';
    if (this.keyring) return 'unlock';
    return this.noKeyring ? 'nokeyring' : 'check';
  }

  /** AC1, AC6: who the account is, and its keyring. A JSON 404 is an account
   *  without one ('nokeyring'): nothing is made here. No network, a 5xx or a
   *  404 page throws and stays in 'check'. */
  async loadKeyring(): Promise<Phase> {
    if (!this.token) throw new Error('Connect this browser to Melaio first.');
    const api = this.api();
    try {
      const me = await api.me();
      if (me.account) this.account = me.account;
      this.teams = me.teams ?? [];
      const ring = await api.keyring();
      this.keyring = ring;
      this.noKeyring = ring === null;
    } catch (e) {
      // A failed load is not "no keyring" (AC6): the screen offers Try again
      // and never sends the person to set one up.
      this.keyring = null;
      this.noKeyring = false;
      throw this.dropDeadToken(e);
    }
    return this.phase();
  }

  /** AC1: opens the account's keyring in memory with its master password, the
   *  one the extension asks for. A wrong one throws and keeps nothing. */
  async unlock(password: string): Promise<void> {
    const ring = this.keyring;
    const accountId = this.account?.id;
    if (!ring || !accountId) throw new Error("Your account's keyring isn't loaded. Try again.");
    if (!(await hasX25519())) {
      throw new Error("This browser can't hold vault keys. Melaio needs Chrome or Edge 133 or newer.");
    }
    let opened: OpenedKeyring;
    try {
      opened = await openKeyring(password, accountId, ring);
    } catch (e) {
      if (e instanceof AccountKeyError && e.problem === 'passphrase') {
        throw new Error("That master password doesn't open your account's vault.");
      }
      throw new Error("Your account's keyring can't be opened: it is damaged or isn't this account's.");
    }
    // Locked or signed out meanwhile: keep nothing.
    if (this.keyring === ring) this.opened = opened;
  }

  /** Drops the keyring, every key and every row from memory. */
  lock(): void {
    this.opened = null;
    this.keyring = null;
    this.noKeyring = false;
    this.ring.clear();
    this.list = [];
    this.rows = [];
    this.plain = new Map();
    this.blocked = [];
  }

  /** Forgets this browser here: the token, the pairing, the session. */
  reset(): void {
    this.lock();
    this.cfg.store.remove(TOKEN);
    this.cfg.store.remove(ACCOUNT_ID);
    this.cfg.store.remove(DEVICE_ID);
    this.cfg.scratch.remove(VERIFIER);
    this.cfg.scratch.remove(PAIR_KEY);
    this.account = null;
    this.teams = [];
  }

  /** AC1: the server's connect page with an S256 challenge, for a token only.
   *  Melaio's pairing asks for a public key: this one is 32 random bytes with
   *  no private key behind it, kept in this tab until the code comes back. No
   *  key is ever wrapped for it and it opens nothing. */
  async connectUrl(name = 'Melaio web vault'): Promise<string> {
    const verifier = b64url(crypto.getRandomValues(new Uint8Array(32)));
    const challenge = b64url(new Uint8Array(await crypto.subtle.digest('SHA-256', utf8(verifier))));
    const publicKey = b64(crypto.getRandomValues(new Uint8Array(32)));
    this.cfg.scratch.set(VERIFIER, verifier);
    this.cfg.scratch.set(PAIR_KEY, publicKey);
    const query = new URLSearchParams({
      challenge,
      redirect: this.cfg.redirect,
      name,
      fingerprint: await fingerprintOf(publicKey),
      publicKey,
    });
    return `${this.cfg.melaioBase}/extension/connect?${query.toString()}`;
  }

  /** AC2: the code the connect page sent back becomes this browser's token. */
  async finishConnect(code: string): Promise<void> {
    const verifier = this.cfg.scratch.get(VERIFIER);
    const publicKey = this.cfg.scratch.get(PAIR_KEY);
    this.cfg.scratch.remove(VERIFIER);
    this.cfg.scratch.remove(PAIR_KEY);
    if (!verifier || !publicKey) throw new Error("This tab didn't start that connection. Connect again.");
    const res = await exchangePairing(this.cfg.apiBase, { code, verifier, publicKey, redirect: this.cfg.redirect }, this.cfg.fetch);
    this.cfg.store.set(TOKEN, res.token);
    if (res.account?.id) this.cfg.store.set(ACCOUNT_ID, res.account.id);
    else this.cfg.store.remove(ACCOUNT_ID);
    if (res.deviceId) this.cfg.store.set(DEVICE_ID, res.deviceId);
    this.account = res.account ?? null;
    this.keyring = null;
    this.noKeyring = false;
  }

  /** AC2/AC3: opens the vault keys the keyring wrapped (and MACed) for itself,
   *  then the items of those vaults. */
  async refresh(): Promise<Phase> {
    const opened = this.opened;
    if (!opened) throw new Error('Unlock first.');
    if (!this.token) throw new Error('Connect this browser to Melaio first.');
    const api = this.api();
    try {
      const me = await api.me();
      if (me.account) this.account = me.account;
      this.teams = me.teams ?? [];
      const blocked = await this.openKeys(api, opened);
      const pulled: Pulled = this.ring.size ? await this.pull(api) : { rows: [], plain: new Map() };
      if (this.opened !== opened) {
        // Locked meanwhile: keep nothing.
        this.ring.clear();
        return this.phase();
      }
      this.blocked = blocked;
      this.rows = pulled.rows;
      this.plain = pulled.plain;
      this.list = visible(pulled.rows);
      // P108 AC3: items still holding plain meta are written back sealed, in the background.
      if (this.plain.size) void this.sealOldMeta().catch(() => 0);
    } catch (e) {
      throw this.dropDeadToken(e);
    }
    return this.phase();
  }

  /** US-P106.6.1 AC1: the owner turns a team's auto-confirm on or off at
   *  Melaio, then reads the flag back from /api/extension/me. A 404 or 405 is
   *  a server without the route: `unsupported`, not the owner's error (AC5). */
  async setTeamAutoConfirm(teamId: string, on: boolean): Promise<TeamAuto> {
    if (!this.token) throw new Error('Connect this browser to Melaio first.');
    const team = this.teams.find((x) => x.id === teamId);
    if (!team || team.role !== 'owner') throw new Error('Only the team owner can turn auto-confirm on or off.');
    const api = new Api(this.cfg.apiBase, this.token, this.cfg.fetch);
    let sent: { autoConfirm?: boolean };
    try {
      sent = await api.setTeamAutoConfirm(teamId, on);
    } catch (e) {
      if (e instanceof ApiError && (e.status === 404 || e.status === 405)) return { unsupported: true };
      throw e;
    }
    const me = await api.me().catch(() => null);
    if (me?.teams) this.teams = me.teams;
    const back = this.teams.find((x) => x.id === teamId)?.autoConfirm;
    return { autoConfirm: typeof back === 'boolean' ? back : sent.autoConfirm === true };
  }

  /** AC3: one item's secrets, opened here. */
  async secrets(id: string): Promise<SecretsBundle> {
    const e = this.list.find((x) => x.id === id);
    if (!e) throw new Error('That item is no longer in this vault.');
    return this.bundleOf(e);
  }

  /** P108 (US-P108.3.2 AC3): writes back sealed every item Melaio still holds
   *  with plain meta that this account may write; how many were written. One
   *  run at a time; refresh() starts one after each pull. */
  sealOldMeta(): Promise<number> {
    const run = this.sealRuns.then(() => this.sealPlainRows(), () => this.sealPlainRows());
    this.sealRuns = run.catch(() => undefined);
    return run;
  }

  private bundleOf(e: RemoteEntry): Promise<SecretsBundle> {
    const key = keyFor(this.ring, `${e.ownerKind}:${e.ownerId}`, e.keyVersion);
    return openSecrets(key, entryAAD(e.ownerKind, e.ownerId, e.id, e.version), e.ciphertext, e.nonce);
  }

  // As the extension's sealOldMeta (US-P108.2.2): the meta as it is, now sealed,
  // the bundle opened and sealed again for the version the write makes, If-Match
  // on the version read. Personal, and a team only where this account is an
  // admin or owner. A 409 or another refusal skips that item until the next pull
  // brings Melaio's copy; offline, a server fault or a lock stops the run.
  private async sealPlainRows(): Promise<number> {
    const opened = this.opened;
    if (!opened || !this.token || !this.plain.size) return 0;
    const api = new Api(this.cfg.apiBase, this.token, this.cfg.fetch);
    const writable = new Set(
      writeTargets(PERSONAL_OWNER, this.account !== null, this.teams, (owner) => this.ring.has(owner)).map((t) => t.owner),
    );
    let sealed = 0;
    for (const [id, meta] of [...this.plain]) {
      if (this.opened !== opened) break;
      const e = this.rows.find((x) => x.id === id);
      if (!e || !writable.has(`${e.ownerKind}:${e.ownerId}`)) continue;
      let bundle: SecretsBundle;
      try {
        bundle = await this.bundleOf(e);
      } catch {
        continue; // Its key isn't here: nothing is written, nothing lost.
      }
      try {
        await this.writeSealed(api, e, meta, bundle);
        sealed++;
      } catch (err) {
        if (err instanceof ApiError && err.status < 500) {
          // Changed in Melaio meanwhile (409) or refused: the next pull brings its copy.
          this.plain.delete(id);
          continue;
        }
        break;
      }
    }
    return sealed;
  }

  private async writeSealed(api: Api, e: RemoteEntry, meta: Meta, bundle: SecretsBundle): Promise<void> {
    const own = this.ring.newest(`${e.ownerKind}:${e.ownerId}`);
    if (!own) throw new Error("That vault isn't unlocked.");
    const version = e.version + 1;
    const sealed = await seal(own.key, entryAAD(e.ownerKind, e.ownerId, e.id, version), utf8(JSON.stringify(bundle)));
    const res = await api.putEntry(
      e.id,
      {
        kind: e.kind,
        meta: await sealMeta(own.key, e.ownerKind, e.ownerId, e.id, version, meta),
        ciphertext: sealed.ciphertext,
        nonce: sealed.nonce,
        keyVersion: own.version,
      },
      { version: e.version, scope: e.scope, teamId: e.teamId },
    );
    const now = { ciphertext: sealed.ciphertext, nonce: sealed.nonce, version: Number(res.version) || version, keyVersion: own.version };
    const swap = (x: RemoteEntry): RemoteEntry => (x.id === e.id ? { ...x, ...now } : x);
    this.rows = this.rows.map(swap);
    this.list = this.list.map(swap);
    this.plain.delete(e.id);
  }

  // AC2, AC3: a key opens only from a wrap Melaio says is for the account and
  // whose MAC the keyring checks. A wrong MAC, no MAC or a wrap for a browser
  // (P105) is left. Nothing is wrapped again or sent. Back: the vaults with a
  // wrong MAC, and those left without any key, to warn about.
  private async openKeys(api: Api, opened: OpenedKeyring): Promise<Blocked[]> {
    const refused = new Map<string, Blocked>();
    for (const w of await api.keys()) {
      const owner = ownerKey(w.ownerKind, w.ownerId);
      if (this.ring.get(owner, w.keyVersion)) continue;
      let reason = await this.verdict(w, opened);
      if (!reason) {
        let raw: Bytes | null = null;
        try {
          raw = await unwrapKey(w.wrappedKey, opened.key, opened.publicKey);
          this.ring.set(owner, w.keyVersion, await vaultKey(raw));
        } catch {
          reason = 'mac'; // Its MAC is right but it won't open: damaged, never used.
        } finally {
          raw?.fill(0);
        }
      }
      if (reason && (reason === 'mac' || !refused.has(owner))) refused.set(owner, this.blockedOf(w, reason));
    }
    return [...refused].filter(([owner, b]) => b.reason === 'mac' || !this.ring.has(owner)).map(([, b]) => b);
  }

  // null: the wrap is the account's and its MAC is right (US-P114.2.1).
  private async verdict(w: KeyWrap, opened: OpenedKeyring): Promise<BlockReason | null> {
    if (w.wrappedFor !== 'account' || typeof w.mac !== 'string' || !w.mac) return 'nomac';
    const accountId = this.account?.id;
    if (!accountId) return 'mac';
    const ok = await checkWrapMac(
      opened.macKey,
      {
        ownerKind: w.ownerKind,
        // The personal vault is MACed under the account's id, as Melaio and the other clients name it.
        ownerId: w.ownerKind === 'user' ? accountId : w.ownerId,
        keyVersion: w.keyVersion,
        wrappedFor: 'account',
        recipient: opened.publicKey,
        wrappedKey: w.wrappedKey,
      },
      w.mac,
    );
    return ok ? null : 'mac';
  }

  private blockedOf(w: KeyWrap, reason: BlockReason): Blocked {
    const personal = w.ownerKind === 'user';
    return {
      ownerKind: w.ownerKind,
      ownerId: personal ? PERSONAL_OWNER : w.ownerId,
      name: personal ? '' : this.teams.find((x) => x.id === w.ownerId)?.name || w.ownerId,
      reason,
    };
  }

  private async pull(api: Api): Promise<Pulled> {
    const latest = new Map<string, Opened>();
    for (const t of pullTargets(PERSONAL_OWNER, this.teams, (owner) => this.ring.has(owner))) {
      let since: string | undefined;
      for (let page = 0; page < MAX_PAGES; page++) {
        const res = await api.changes(t.scope, t.teamId, since);
        // A page's metas open together: a 1 000-item vault opens well under a second.
        for (const o of await Promise.all((res.entries ?? []).map((row) => this.openRow(row, t)))) {
          if (o) latest.set(o.entry.id, o);
        }
        if (!res.nextCursor) break;
        since = res.nextCursor;
      }
    }
    const rows: RemoteEntry[] = [];
    const plain = new Map<string, Meta>();
    for (const o of latest.values()) {
      if (o.entry.deleted) continue;
      rows.push(o.entry);
      if (o.plain) plain.set(o.entry.id, o.plain);
    }
    return { rows, plain };
  }

  // AC1: one row with its meta opened. Sealed meta opens under the item's vault
  // key, owner, id and version; old plain meta reads as it is. A sealed meta
  // that won't open (its key isn't here, or it was moved from another item)
  // leaves the row out: it would only show an empty item.
  private async openRow(row: RemoteRow, t: PullTarget): Promise<Opened | null> {
    const raw = row.meta && typeof row.meta === 'object' && !Array.isArray(row.meta) ? (row.meta as Meta) : {};
    const at = (meta: Meta) => entryOf({ ...row, meta }, t.scope, t.teamId, t.ownerKind, t.ownerId);
    if (row.deleted) return { entry: at({}) };
    if (!isSealedMeta(raw)) return { entry: at(raw), plain: raw };
    try {
      const key = keyFor(this.ring, t.owner, Number(row.keyVersion ?? row.key_version ?? 1));
      return { entry: at(await openMeta(key, t.ownerKind, t.ownerId, String(row.id ?? ''), Number(row.version ?? 0), raw)) };
    } catch {
      return null;
    }
  }

  // A 401: Melaio no longer takes the token (signed out or revoked): keep
  // nothing and connect again. Any other error comes back as it is.
  private dropDeadToken(e: unknown): unknown {
    if (!(e instanceof ApiError && e.status === 401)) return e;
    this.lock();
    this.cfg.store.remove(TOKEN);
    this.cfg.store.remove(ACCOUNT_ID);
    this.cfg.store.remove(DEVICE_ID);
    return new Error('Melaio no longer accepts this browser. Connect it again.');
  }

  private api(): Api {
    return new Api(this.cfg.apiBase, this.token, this.cfg.fetch);
  }
}

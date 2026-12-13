// The web vault as a browser of its own (P105, US-P105.2.2). On first open a
// master password wraps an X25519 identity made here (AC1); the tab pairs with
// Melaio as a waiting browser and waits until an approved browser wraps the
// vault key for it (AC2), then opens the vaults the extension opens (AC3). It is
// only ever approved (AC4). Clear keys stay in this object's memory; only the
// wrapped identity and the device token are kept across reloads.
// P108 (US-P108.3.2): item meta comes sealed ({v: 2, enc, folderId?}) or old
// and plain; both open here, in memory only (AC1, AC4). Every write sends it
// sealed (AC2), and items still plain are written back sealed after a pull (AC3).
import { AdminApi } from './admin.ts';
import { TeamsClient } from './teamsapi.ts';
import { Api, ApiError, ConsoleHttp, exchangePairing } from './api.ts';
import type { Fetch } from './api.ts';
import { b64, b64url, unb64, utf8 } from './b64.ts';
import type { Bytes } from './b64.ts';
import {
  DEFAULT_ITERATIONS, deriveKek, entryAAD, fingerprint as fingerprintOf, hasX25519, importIdentity,
  isSealedMeta, newIdentity, newSalt, openMeta, openSecrets, seal, sealMeta, unwrapBytes, unwrapKey, vaultKey,
  wrapBytes,
} from './crypto.ts';
import type { Meta } from './crypto.ts';
import { entryOf, pullTargets, visible, writeTargets } from './entries.ts';
import type { PullTarget, RemoteRow } from './entries.ts';
import { Keyring, keyFor } from './keyring.ts';
import type { KV } from './store.ts';
import { PERSONAL_OWNER } from './types.ts';
import type { Account, RemoteEntry, SecretsBundle, Team } from './types.ts';

export interface DeviceRecord {
  publicKey: string;
  fingerprint: string;
  salt: string;
  iterations: number;
  /** The identity's PKCS#8, wrapped with the master password's KEK. */
  wrappedPrivate: string;
}

export interface VaultConfig {
  /** Where /api lives: '' for this origin. */
  apiBase: string;
  /** Where melaio.com's connect page lives. */
  melaioBase: string;
  /** This app's address: the connect page sends the one-time code back here. */
  redirect: string;
  /** Kept across reloads: the wrapped identity and the device token. */
  store: KV;
  /** This tab only: the PKCE verifier while melaio.com is open. */
  scratch: KV;
  fetch?: Fetch;
  /** PBKDF2 rounds for a new master password; tests use fewer. */
  iterations?: number;
}

export type Phase = 'setup' | 'connect' | 'unlock' | 'waiting' | 'open';

// A pulled row with its meta opened; `plain` is its meta when Melaio still holds
// it unsealed (P108), so sealOldMeta can write it back as it is.
interface Opened { entry: RemoteEntry; plain?: Meta }
interface Pulled { rows: RemoteEntry[]; plain: Map<string, Meta> }

const DEVICE = 'device';
const TOKEN = 'token';
const DEVICE_ID = 'deviceId';
const VERIFIER = 'verifier';
const MIN_PASSWORD = 8;
const MAX_PAGES = 50;

/** US-P106.6.1: what the owner's switch gets back: the team's flag as Melaio
 *  reads it after the change, or a server without the route (AC5). */
export type TeamAuto = { autoConfirm: boolean; unsupported?: undefined } | { unsupported: true; autoConfirm?: undefined };

export class WebVault {
  private readonly cfg: VaultConfig;
  private identity: CryptoKey | null = null;
  private readonly ring = new Keyring<CryptoKey>();
  private list: RemoteEntry[] = [];
  /** P108: every live row pulled, folders included, its meta opened. Memory only. */
  private rows: RemoteEntry[] = [];
  /** P108: rows Melaio still holds with plain meta, and that meta. Memory only. */
  private plain = new Map<string, Meta>();
  private sealRuns: Promise<unknown> = Promise.resolve();
  account: Account | null = null;
  teams: Team[] = [];

  constructor(cfg: VaultConfig) {
    this.cfg = cfg;
  }

  device(): DeviceRecord | null {
    const raw = this.cfg.store.get(DEVICE);
    if (!raw) return null;
    try {
      return JSON.parse(raw) as DeviceRecord;
    } catch {
      return null;
    }
  }

  get fingerprint(): string {
    return this.device()?.fingerprint ?? '';
  }

  get unlocked(): boolean {
    return this.identity !== null;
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
   *  cookie) and locks. The browser stays paired: its key isn't removed. */
  async signOut(): Promise<void> {
    await new ConsoleHttp(this.cfg.apiBase, '', this.cfg.fetch).send('/api/auth/sign-out', 'POST', '{}', true).catch(() => undefined);
    this.lock();
  }

  private get token(): string {
    return this.cfg.store.get(TOKEN) ?? '';
  }

  phase(): Phase {
    if (!this.device()) return 'setup';
    if (!this.token) return 'connect';
    if (!this.identity) return 'unlock';
    return this.ring.size ? 'open' : 'waiting';
  }

  /** AC1: a new X25519 identity, wrapped with the master password. */
  async setup(password: string): Promise<DeviceRecord> {
    if (this.device()) throw new Error('This browser already has a master password.');
    if (password.trim().length < MIN_PASSWORD) throw new Error(`Use at least ${MIN_PASSWORD} characters.`);
    if (!(await hasX25519())) {
      throw new Error("This browser can't hold vault keys. Melaio needs Chrome or Edge 133 or newer.");
    }
    const salt = newSalt();
    const iterations = this.cfg.iterations ?? DEFAULT_ITERATIONS;
    const kek = await deriveKek(password, salt, iterations);
    const id = await newIdentity();
    const pkcs8 = unb64(id.privatePkcs8);
    try {
      const record: DeviceRecord = {
        publicKey: id.publicKey,
        fingerprint: await fingerprintOf(id.publicKey),
        salt,
        iterations,
        wrappedPrivate: await wrapBytes(kek, pkcs8),
      };
      // Read the wrap back before keeping it: one that can't open locks this browser out.
      const back = await unwrapBytes(kek, record.wrappedPrivate);
      const same = b64(back) === b64(pkcs8);
      back.fill(0);
      if (!same) throw new Error('The new key did not check out; nothing was saved.');
      this.cfg.store.set(DEVICE, JSON.stringify(record));
      this.identity = id.key;
      return record;
    } finally {
      pkcs8.fill(0);
    }
  }

  async unlock(password: string): Promise<void> {
    const d = this.needDevice();
    const kek = await deriveKek(password, d.salt, d.iterations);
    let pkcs8: Bytes;
    try {
      pkcs8 = await unwrapBytes(kek, d.wrappedPrivate);
    } catch {
      throw new Error("That master password doesn't open this browser's vault.");
    }
    try {
      this.identity = await importIdentity(b64(pkcs8));
    } finally {
      pkcs8.fill(0);
    }
  }

  lock(): void {
    this.identity = null;
    this.ring.clear();
    this.list = [];
    this.rows = [];
    this.plain = new Map();
  }

  /** Forgets this browser here: the identity, the token, the session. */
  reset(): void {
    this.lock();
    this.cfg.store.remove(DEVICE);
    this.cfg.store.remove(TOKEN);
    this.cfg.store.remove(DEVICE_ID);
    this.cfg.scratch.remove(VERIFIER);
    this.account = null;
    this.teams = [];
  }

  /** AC2: melaio.com's connect page, with this browser's key, fingerprint and
   *  an S256 challenge; the verifier stays in this tab. */
  async connectUrl(name = 'Melaio web vault'): Promise<string> {
    const d = this.needDevice();
    const verifier = b64url(crypto.getRandomValues(new Uint8Array(32)));
    const challenge = b64url(new Uint8Array(await crypto.subtle.digest('SHA-256', utf8(verifier))));
    this.cfg.scratch.set(VERIFIER, verifier);
    const query = new URLSearchParams({
      challenge,
      redirect: this.cfg.redirect,
      name,
      fingerprint: d.fingerprint,
      publicKey: d.publicKey,
    });
    return `${this.cfg.melaioBase}/extension/connect?${query.toString()}`;
  }

  /** AC2: the code the connect page sent back becomes this browser's token. */
  async finishConnect(code: string): Promise<void> {
    const d = this.needDevice();
    const verifier = this.cfg.scratch.get(VERIFIER);
    this.cfg.scratch.remove(VERIFIER);
    if (!verifier) throw new Error("This tab didn't start that connection. Connect again.");
    const res = await exchangePairing(
      this.cfg.apiBase,
      { code, verifier, publicKey: d.publicKey, redirect: this.cfg.redirect },
      this.cfg.fetch,
    );
    this.cfg.store.set(TOKEN, res.token);
    if (res.deviceId) this.cfg.store.set(DEVICE_ID, res.deviceId);
    this.account = res.account ?? null;
  }

  /** AC2/AC3: asks Melaio whether the key arrived; once it did, opens the vaults. */
  async refresh(): Promise<Phase> {
    const d = this.needDevice();
    const identity = this.identity;
    if (!identity) throw new Error('Unlock first.');
    if (!this.token) throw new Error('Connect this browser to Melaio first.');
    const api = new Api(this.cfg.apiBase, this.token, this.cfg.fetch);
    try {
      const me = await api.me();
      if (me.account) this.account = me.account;
      this.teams = me.teams ?? [];
      if (me.device?.pending) return this.phase();
      await this.openKeys(api, identity, d.publicKey);
      const pulled: Pulled = this.ring.size ? await this.pull(api) : { rows: [], plain: new Map() };
      if (this.identity !== identity) {
        // Locked meanwhile: keep nothing.
        this.ring.clear();
        return this.phase();
      }
      this.rows = pulled.rows;
      this.plain = pulled.plain;
      this.list = visible(pulled.rows);
      // P108 AC3: items still holding plain meta are written back sealed, in the background.
      if (this.plain.size) void this.sealOldMeta().catch(() => 0);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) {
        // Denied or revoked: the token is dead; connect again.
        this.cfg.store.remove(TOKEN);
        this.cfg.store.remove(DEVICE_ID);
        this.ring.clear();
        this.list = [];
        this.rows = [];
        this.plain = new Map();
        throw new Error('Melaio no longer accepts this browser. Connect it again.');
      }
      throw e;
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
    const identity = this.identity;
    if (!identity || !this.token || !this.plain.size) return 0;
    const api = new Api(this.cfg.apiBase, this.token, this.cfg.fetch);
    const writable = new Set(
      writeTargets(PERSONAL_OWNER, this.account !== null, this.teams, (owner) => this.ring.has(owner)).map((t) => t.owner),
    );
    let sealed = 0;
    for (const [id, meta] of [...this.plain]) {
      if (this.identity !== identity) break;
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

  private async openKeys(api: Api, identity: CryptoKey, publicKey: string): Promise<void> {
    for (const w of await api.keys()) {
      const ownerId = w.ownerKind === 'user' ? PERSONAL_OWNER : w.ownerId;
      const owner = `${w.ownerKind}:${ownerId}`;
      if (this.ring.get(owner, w.keyVersion)) continue;
      let raw: Bytes | null = null;
      try {
        raw = await unwrapKey(w.wrappedKey, identity, publicKey);
        this.ring.set(owner, w.keyVersion, await vaultKey(raw));
      } catch {
        // Wrapped for another browser, or damaged: that vault stays shut.
      } finally {
        raw?.fill(0);
      }
    }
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

  private needDevice(): DeviceRecord {
    const d = this.device();
    if (!d) throw new Error('Set a master password first.');
    return d;
  }
}

// US-SH3.4.1: SCR-TEAMS-LIST and SCR-TEAMS-DETAIL with a fake API; AC5: the
// client never sends a key, a wrap or an item.
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, test } from 'vitest';
import { t } from '../src/i18n.ts';
import type { Fetch } from '../src/lib/api.ts';
import { routeOf } from '../src/lib/route.ts';
import { TeamsClient } from '../src/lib/teamsapi.ts';
import type { MyTeam, PendingList, TeamMemberRow, TeamsApi } from '../src/lib/teamsapi.ts';
import {
  canRemove, canSetRole, DeleteForm, deleteAllowed, groupFingerprint, InviteLink, keyNotice, memberState, TeamDetailView, TeamsList, TeamsScreen,
} from '../src/teams.tsx';
import type { DetailProps } from '../src/teams.tsx';

const noop = () => undefined;
const esc = (s: string) => s.replace(/'/g, '&#x27;');
const FP = '5RRFQ4ZRRAPXS6LFFB44KGUQAW';

const OPS: MyTeam = { id: 't1', name: 'Ops', keyVersion: 1, autoConfirm: false, role: 'owner', members: 3 };
const MEMBERS: TeamMemberRow[] = [
  { userId: 'u-me', role: 'owner', joinedAt: '', name: 'Me', email: 'me@example.com', signingKey: 'sk', endorsement: null },
  { userId: 'u-adm', role: 'admin', joinedAt: '', name: 'Adm', email: 'adm@example.com', signingKey: 'sk2', endorsement: 'e' },
  { userId: 'u-ana', role: 'member', joinedAt: '', name: 'Ana', email: 'ana@example.com', signingKey: null, endorsement: null },
];
const PENDING: PendingList = {
  teamId: 't1',
  keyVersion: 1,
  autoConfirm: false,
  keyed: true,
  pending: [{ userId: 'u-ana', name: 'Ana', email: 'ana@example.com', role: 'member', joinedAt: '', publicKey: 'pk', fingerprint: FP }],
  noKeyring: [],
};

function detail(over: Partial<DetailProps> = {}): string {
  const props: DetailProps = {
    team: OPS, meId: 'u-me', members: MEMBERS, pending: PENDING, invites: [], made: null, tab: 'members', busy: false,
    onTab: noop, onBack: noop, onRemove: noop, onRole: noop, onInvite: noop, onRevoke: noop, onRename: noop, onAutoConfirm: noop, onDelete: noop,
    ...over,
  };
  return renderToStaticMarkup(<TeamDetailView {...props} />);
}

describe('the rules the screens follow', () => {
  test('who removes whom and who changes roles, as the server allows it', () => {
    expect(canRemove('owner', 'admin', false)).toBe(true);
    expect(canRemove('admin', 'member', false)).toBe(true);
    expect(canRemove('admin', 'admin', false)).toBe(false);
    expect(canRemove('member', 'member', false)).toBe(false);
    expect(canRemove('owner', 'member', true)).toBe(false);
    expect(canSetRole('owner', false)).toBe(true);
    expect(canSetRole('owner', true)).toBe(false);
    expect(canSetRole('admin', false)).toBe(false);
    expect(canSetRole('member', false)).toBe(false);
  });

  test('states, the key notice, the fingerprint and deleting by name', () => {
    expect(memberState('u-ana', PENDING)).toBe('pending');
    expect(memberState('u-me', PENDING)).toBe('confirmed');
    expect(memberState('u-me', null)).toBeNull();
    expect(keyNotice({ ...PENDING, keyed: false, keyVersion: 2 })).toBe('rotate');
    expect(keyNotice({ ...PENDING, keyed: false, keyVersion: 1 })).toBe('firstKey');
    expect(keyNotice(PENDING)).toBeNull();
    expect(groupFingerprint(FP)).toBe('5RRF Q4ZR RAPX S6LF FB44 KGUQ AW');
    expect(deleteAllowed(' Ops ', 'Ops')).toBe(true);
    expect(deleteAllowed('ops', 'Ops')).toBe(false);
    expect(routeOf('/vi/account/teams/invite')).toBe('teams');
  });
});

describe('AC1 — my teams and the invitations for me', () => {
  test('invitations come first with Accept; each team shows its role, members and waiting count; New team', () => {
    const html = renderToStaticMarkup(
      <TeamsList
        teams={[OPS, { ...OPS, id: 't2', name: 'Design', role: 'member', members: 5 }]}
        waiting={{ t1: 2 }}
        invites={[{ id: 'i1', teamId: 't9', teamName: 'Infra', role: 'member', expiresAt: '2026-12-19T00:00:00Z' }]}
        busy={false}
        canCreate
        onOpen={noop}
        onAccept={noop}
        onCreate={noop}
      />,
    );
    expect(html.indexOf('Infra')).toBeLessThan(html.indexOf('Ops'));
    expect(html).toContain(esc(t('accept')));
    expect(html).toContain(esc(t('waitingCount', '2')));
    expect(html).toContain(esc(t('membersCount', '5')));
    expect(html).toContain(esc(t('roleOwner')));
    expect(html).toContain('id="new-team"');
    const denied = renderToStaticMarkup(
      <TeamsList teams={[]} waiting={{}} invites={[]} busy={false} canCreate={false} onOpen={noop} onAccept={noop} onCreate={noop} />,
    );
    expect(denied).toContain(esc(t('teamCreateDenied')));
    expect(denied).not.toContain('id="new-team"');
  });

  test('the screen shows the list', () => {
    const api = {} as TeamsApi;
    const html = renderToStaticMarkup(<TeamsScreen api={api} meId="u-me" initial={{ teams: [OPS] }} />);
    expect(html).toContain('Ops');
    expect(html).toContain(esc(t('teamsHelp')));
  });

  test('an invitation link names its team, role, expiry and inviter; another address gets no Accept', () => {
    const invite = {
      teamId: 't9', teamName: 'Infra', role: 'admin' as const, expiresAt: '2026-12-19T00:00:00Z', invitedBy: 'Lan', members: 4, forYou: true,
    };
    const html = renderToStaticMarkup(<InviteLink invite={invite} problem="" busy={false} onAccept={noop} />);
    expect(html).toContain(esc(t('inviteTeam', 'Infra', t('roleTeamAdmin'))));
    expect(html).toContain(esc(t('membersCount', '4')));
    expect(html).toContain(esc(t('inviteExpires', '2026-12-19')));
    expect(html).toContain(esc(t('invitedBy', 'Lan')));
    expect(html).toContain(esc(t('accept')));
    const other = renderToStaticMarkup(<InviteLink invite={{ ...invite, forYou: false }} problem="" busy={false} onAccept={noop} />);
    expect(other).toContain(esc(t('inviteOtherEmail')));
    expect(other).not.toContain(esc(t('accept')));
    const refused = renderToStaticMarkup(<InviteLink invite={null} problem="this invitation has expired" busy={false} onAccept={noop} />);
    expect(refused).toContain('this invitation has expired');
    expect(refused).not.toContain(esc(t('accept')));
  });
});

describe('AC2, AC3 — a team for its owner', () => {
  test('members with their state; a waiting one shows the fingerprint and where to Confirm; no Confirm button', () => {
    const html = detail();
    for (const e of ['me@example.com', 'adm@example.com', 'ana@example.com']) expect(html).toContain(e);
    expect(html).toContain(esc(t('stPending')));
    expect(html).toContain('5RRF Q4ZR RAPX S6LF FB44 KGUQ AW');
    expect(html).toContain(esc(t('confirmInApp')));
    expect(html).not.toMatch(/<button[^>]*>(Confirm|Duyệt)<\/button>/);
    // The owner removes the admin and the member, and changes their roles, not their own.
    expect(html.split(`>${esc(t('actRemove'))}</button>`).length - 1).toBe(2);
    expect(html.split('<select').length - 1).toBe(2);
    expect(html).toContain(esc(t('roleNote')));
    expect(html).toContain(`>${esc(t('tabInvites'))}`);
  });

  test('invites: the form, the made link with Email sent, Revoke on each', () => {
    const html = detail({
      tab: 'invites',
      made: { id: 'i1', email: 'new@example.com', role: 'member', expiresAt: '', link: 'https://vault.example.com/en/account/teams/invite?token=x', mailed: true },
      invites: [{ id: 'i1', email: 'new@example.com', role: 'member', expiresAt: '2026-12-19T00:00:00Z', invitedBy: null, createdAt: '' }],
    });
    expect(html).toContain('type="email"');
    expect(html).toContain('<option value="admin"');
    expect(html).toContain('invite?token=x');
    expect(html).toContain(esc(t('emailSent')));
    expect(html.split(`>${esc(t('revoke'))}</button>`).length - 1).toBe(1);
  });

  test('AC4: settings: rename, auto-confirm, delete only once the name is typed; the key notices', () => {
    const html = detail({ tab: 'settings' });
    expect(html).toContain(esc(t('renameTeam')));
    expect(html).toContain('type="checkbox"');
    expect(html).toContain('id="delete-team-open"');
    expect(html).not.toContain('id="delete-team"');
    expect(detail({ pending: { ...PENDING, keyed: false, keyVersion: 2 } })).toContain(esc(t('rotateNeeded')));
    expect(detail({ pending: { ...PENDING, keyed: false } })).toContain(esc(t('firstKeyNeeded')));
  });

  test('AC4: the dialog deletes only once the name is typed again, and Close leaves', () => {
    const form = renderToStaticMarkup(<DeleteForm name="Ops" busy={false} onClose={noop} onDelete={noop} />);
    expect(form).toContain('id="delete-team-title"');
    expect(form).toContain(esc(t('deleteTeamHelp')));
    expect(form).toMatch(/id="delete-team" disabled=""/);
    expect(form).toContain(esc(t('close')));
  });
});

describe('AC2 — role changes and what each role sees', () => {
  test('an admin manages members but changes no role', () => {
    const team: MyTeam = { ...OPS, role: 'admin' };
    const html = detail({ team, meId: 'u-adm' });
    expect(html).not.toContain('<select');
    expect(html.split(`>${esc(t('actRemove'))}</button>`).length - 1).toBe(1);
    expect(html).not.toContain(esc(t('roleNote')));
    expect(html).toContain(`>${esc(t('tabInvites'))}`);
  });

  test('no actions, no Invites tab, settings read-only', () => {
    const team: MyTeam = { ...OPS, role: 'member' };
    const html = detail({ team, meId: 'u-ana', pending: null });
    expect(html).not.toContain(esc(t('actRemove')));
    expect(html).not.toContain('<select');
    expect(html).not.toContain(`>${esc(t('tabInvites'))}`);
    expect(html).not.toContain(esc(t('colStatus')));
    const settings = detail({ team, meId: 'u-ana', pending: null, tab: 'settings' });
    expect(settings).toContain(esc(t('ownerOnlySettings')));
    expect(settings).not.toContain('type="checkbox"');
    expect(settings).not.toContain('id="delete-team"');
  });
});

describe('AC5 — the client sends no key, wrap or item', () => {
  test('every call carries only names, emails, roles or the auto-confirm flag, with the device token and no cookie', async () => {
    const sent: { url: string; init?: RequestInit }[] = [];
    const fetcher: Fetch = async (url, init) => {
      sent.push({ url, init });
      const list = (init?.method ?? 'GET') === 'GET' && !url.includes('/pending');
      return new Response(list ? '[]' : '{}', { status: 200, headers: { 'content-type': 'application/json' } });
    };
    const c = new TeamsClient('', 'mld_token', fetcher);
    await c.list();
    await c.mine();
    await c.preview('tok');
    await c.accept('i1');
    await c.create('Ops');
    await c.rename('t1', 'Ops 2');
    await c.members('t1');
    await c.pending('t1');
    await c.invites('t1');
    await c.invite('t1', 'a@example.com', 'member');
    await c.revokeInvite('t1', 'i1');
    await c.setRole('t1', 'u1', 'member');
    await c.removeMember('t1', 'u1');
    await c.setAutoConfirm('t1', true);
    await c.remove('t1');
    expect(sent).toHaveLength(15);
    const allowed = new Set(['name', 'email', 'role', 'autoConfirm']);
    for (const { url, init } of sent) {
      expect(url).not.toMatch(/\/api\/vault\/(keys|rotate|keyring|entries)/);
      expect(init?.credentials).toBe('same-origin');
      expect((init?.headers as Record<string, string>).authorization).toBe('Bearer mld_token');
      if (init?.body) {
        const body = JSON.parse(String(init.body)) as Record<string, unknown>;
        for (const k of Object.keys(body)) expect(allowed.has(k)).toBe(true);
        expect(String(init.body)).not.toMatch(/wrappedKey|ciphertext|secret|privateKey|signature/);
      }
    }
  });
});

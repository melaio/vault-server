// The vault shapes the web vault reads, copied from
// ../melaio-vault-extension/src/lib/types.ts (core.VaultEntry, SecretsBundle).

export type Kind =
  | 'login' | 'note' | 'card' | 'identity' | 'api' | 'document'
  | 'ssh' | 'key' | 'env' | 'snippet' | 'db' | 'broker'
  | 'folder' | 'passkey';

export type Scope = 'personal' | 'team';
export type OwnerKind = 'user' | 'team';

// The personal vault's owner id in the entry AAD and the keyring, as P94 and
// the extension use it — never the account's id.
export const PERSONAL_OWNER = 'me';

export interface Account { id: string; email: string; name?: string }
// autoConfirm: the team's flag, as /api/extension/me names it (US-P106.6.1).
export interface Team { id: string; name: string; role: string; autoConfirm?: boolean }

export interface SecretsBundle {
  password?: string;
  passphrase?: string;
  key?: string;
  env?: string;
  number?: string;
  cvv?: string;
  pin?: string;
  text?: string;
  idnumber?: string;
  totp?: string;
}

export interface RemoteEntry {
  id: string;
  kind: Kind;
  name: string;
  scope: Scope;
  teamId?: string;
  ownerKind: OwnerKind;
  ownerId: string;
  url?: string;
  user?: string;
  host?: string;
  folderId?: string;
  tags?: string[];
  updated: number;
  used?: number;
  ciphertext: string;
  nonce: string;
  version: number;
  keyVersion: number;
  deleted?: boolean;
}

export interface KeyWrap {
  ownerKind: OwnerKind;
  ownerId: string;
  keyVersion: number;
  wrappedKey: string;
  /** 'account' for a keyring wrap, 'device' for a browser's (P114). */
  wrappedFor?: 'account' | 'device';
  mac?: string;
  signature?: string;
}

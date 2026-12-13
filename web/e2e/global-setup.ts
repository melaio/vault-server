// Builds the server the specs run once: .e2e/vault-server at the repo root.
import { execFileSync } from 'node:child_process';
import { BIN, ROOT } from './harness.ts';

export default function globalSetup(): void {
  execFileSync('go', ['build', '-o', BIN, './cmd/vault-server'], { cwd: ROOT, stdio: 'inherit' });
}

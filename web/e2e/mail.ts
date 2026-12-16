// A tiny SMTP server for the e2e specs: the vault-server sends its emails here
// (SMTP_URL=smtp://127.0.0.1:port, no TLS, no password) and a spec reads them.
// Only what net/smtp says is answered: EHLO, MAIL, RCPT, DATA, QUIT.
import { createServer } from 'node:net';
import type { AddressInfo, Socket } from 'node:net';

export interface Mail {
  to: string[];
  /** The message as sent, quoted-printable undone. */
  text: string;
}

export interface Smtp {
  url: string;
  mails: Mail[];
  /** The first email to `to` from index `since` on, waiting for it. */
  next(to: string, since?: number, ms?: number): Promise<Mail>;
  stop(): void;
}

const unQuote = (s: string): string =>
  s.replace(/=\r?\n/g, '').replace(/=([0-9A-F]{2})/gi, (_, hex: string) => String.fromCharCode(parseInt(hex, 16)));

export async function startSmtp(): Promise<Smtp> {
  const mails: Mail[] = [];
  const sockets = new Set<Socket>();
  const server = createServer((sock) => {
    sockets.add(sock);
    sock.on('close', () => sockets.delete(sock));
    sock.setEncoding('utf8');
    const say = (line: string) => sock.write(`${line}\r\n`);
    let buf = '';
    let data: string[] | null = null;
    let to: string[] = [];
    say('220 e2e ESMTP');
    sock.on('data', (chunk: string) => {
      buf += chunk;
      for (let at = buf.indexOf('\r\n'); at >= 0; at = buf.indexOf('\r\n')) {
        const line = buf.slice(0, at);
        buf = buf.slice(at + 2);
        if (data) {
          if (line === '.') {
            mails.push({ to, text: unQuote(data.join('\n')) });
            data = null;
            to = [];
            say('250 OK');
          } else data.push(line.startsWith('..') ? line.slice(1) : line);
          continue;
        }
        const verb = line.slice(0, 4).toUpperCase();
        if (verb === 'EHLO') sock.write('250-e2e\r\n250 8BITMIME\r\n');
        else if (verb === 'RCPT') {
          to.push(/<([^>]*)>/.exec(line)?.[1] ?? line);
          say('250 OK');
        } else if (verb === 'DATA') {
          data = [];
          say('354 End with .');
        } else if (verb === 'QUIT') {
          say('221 Bye');
          sock.end();
        } else say('250 OK');
      }
    });
  });
  await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
  const { port } = server.address() as AddressInfo;
  return {
    url: `smtp://127.0.0.1:${port}`,
    mails,
    async next(address, since = 0, ms = 10_000) {
      for (const end = Date.now() + ms; Date.now() < end; await new Promise((r) => setTimeout(r, 100))) {
        const hit = mails.slice(since).find((m) => m.to.includes(address));
        if (hit) return hit;
      }
      throw new Error(`no email to ${address} in ${ms} ms (${mails.length} in all)`);
    },
    stop() {
      for (const s of sockets) s.destroy();
      server.close();
    },
  };
}

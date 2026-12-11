# Security policy

Melaio Vault Server stores password-manager data. We take reports seriously and
thank everyone who reports responsibly.

## Reporting a vulnerability

**Please don't open a public issue, discussion or pull request for a security
problem.**

Report it privately through GitHub's private vulnerability reporting:
<https://github.com/melaio/vault-server/security/advisories/new>.

Please include:

- the affected version or commit, and the database used (SQLite or PostgreSQL);
- what an attacker can do, and what access they need first;
- the steps or a proof of concept to reproduce it.

We aim to acknowledge a report within a few working days and to keep you
informed until a fix is released. We credit reporters in the advisory unless
you ask us not to.

## Supported versions

The project is pre-release. Until 1.0, only the latest release gets security
fixes.

## Threat model

The server is designed to be **zero-knowledge**: all vault encryption happens
on the clients. The server holds ciphertext, keys wrapped for each device or
member, a hash of the recovery verifier and the encrypted recovery blob.

In scope, for example:

- reading or changing another account's or another team's data;
- bypassing device approval, recovery rate limits or team roles;
- getting a session or device token you were not given;
- the server learning or logging secrets it should never see or keep;
- injection, request smuggling or similar flaws in the server.

Out of scope:

- attacks that need full control of the host, the database or the reverse
  proxy;
- weaknesses in a deployment's own TLS or proxy configuration;
- denial of service by sheer volume;
- the Melaio clients themselves. Report those to Melaio through
  <https://melaio.com>.

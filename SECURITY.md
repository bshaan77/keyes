# Security policy

Report suspected security issues through [GitHub's private vulnerability form](https://github.com/bshaan77/keyes/security/advisories/new). If the form is unavailable, open an issue asking the maintainer for a private contact and omit technical details.

Include the commit or version, platform, affected deployment mode, expected boundary and a minimal reproduction using a synthetic provider. Remove tokens, private endpoints and identifying data. If a credential was exposed, revoke it with the issuer.

Security fixes target the current main branch during initial development. There are no maintained release branches yet. The maintainer will coordinate remediation and disclosure with the reporter.

## Deployment boundary

All clients of one gateway process share configured credentials and permissions. Keep the HTTP listener on loopback. Run separate processes for independent identities. Treat config files as trusted code and treat successful provider output as untrusted data. Read the [operating assumptions](docs/design.md#limits-and-operating-assumptions) before deployment.

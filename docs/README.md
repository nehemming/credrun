# credrun documentation

New to credrun? Start with the [README](../README.md), which explains what it is for and sets up your first secret.

**Guides**

- [Installation](install.md): install, update or remove credrun, and check a download.
- [Practice run](practice.md): try it with a pretend password manager.
- [Password managers](password-managers.md): how they work with credrun. Each has a page of its own:
  [AWS Secrets Manager](providers/aws.md), [Azure Key Vault](providers/azure.md),
  [Google Cloud Secret Manager](providers/google.md), [Keeper](providers/keeper.md), [1Password](providers/1password.md), and
  [Vault and OpenBao](providers/vault.md).
- [Common tasks](common-tasks.md): shorter commands, several accounts, `.env` files and teams.
- [Docker](docker.md): give secrets to containers.
- [Go package](go.md): read secrets in your own program.
- [Security](security.md): how secrets are protected, and what credrun cannot do.

**Reference**

- [Commands](commands.md): every command and option.
- [Configuration](configuration.md): every setting.
- [Go package reference](https://pkg.go.dev/github.com/nehemming/credrun): every type and function.

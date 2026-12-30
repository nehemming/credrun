# Vault and OpenBao

credrun can read secrets from HashiCorp Vault and from OpenBao, which work in the same way. This page uses the `vault` command. For OpenBao,
write `bao` instead. In credrun, both are called `vault`.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- The address of a Vault or OpenBao server
- The `vault` or `bao` command, to log in
- Secrets in the KV engine, which is the usual place for passwords and tokens

No server? The [practice run](../practice.md) starts one on your own computer.

## Set it up

### 1. Store a secret

This reads the value from the keyboard, so that it doesn't stay in your terminal's history. Type the value, and press Ctrl-D twice, without
pressing Enter:

```text
vault kv put kv/myapp/database password=-
```

### 2. Allow yourself to read it

This policy allows only reading, and only below `myapp`. The part `data/` is there for version 2 of the engine, and
not for version 1:

```text
path "kv/data/myapp/*" {
  capabilities = ["read"]
}
```

For [`credrun import`](../common-tasks.md#move-a-env-file), use `["create", "read"]`.

### 3. Log in

Use the way that your organization has chosen. The simplest is:

```text
vault login
```

credrun reads the token that this keeps in `~/.vault-token`. If the variable `VAULT_TOKEN` or `BAO_TOKEN` is set, it uses that instead.

### 4. Tell credrun

Give it the address of the server:

```bash
credrun provider configure vault --set address=https://vault.example.com:8200
```

Then give the secret a short name:

```bash
credrun secret add vault-database --provider vault --ref "kv/myapp/database#password"
```

### 5. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=vault-database
```

```text
credrun check -v
```

```text
credrun psql
```

## Addresses

An address tells credrun where one secret is. You use it after `--ref`, or as `ref` in the settings file.

| Address | What it is |
| --- | --- |
| `kv/myapp/database#password` | The mount, the path, and the field, which it always needs |

Write the path as `vault kv get` does, without the `data/` of version 2. credrun finds out which version it is. It reads only the KV engine,
and always the newest value.

## Settings

| Setting | When you need it |
| --- | --- |
| `address` | Always. It has to start with `https://`, unless the server is on this computer. credrun does not use `VAULT_ADDR` |
| `namespace` | If your organization uses namespaces |

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off.
You can write it yourself, too:

```yaml
providers:
  vault:
    enabled: true
    address: https://vault.example.com:8200

default_provider: vault

secrets:
  vault-database:
    provider: vault
    ref: kv/myapp/database#password

programs:
  psql:
    secrets:
      PGPASSWORD: vault-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `you are not logged in` | `vault login` |
| `the login does not allow this, or has expired` | Log in again. If that does not help, you need the policy in step 2, or the mount's name is wrong |
| `there is no such secret` | Check the path with `vault kv get` |
| `credrun reads only the KV secrets engine` | The mount has another engine, such as `database` or `ssh` |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.

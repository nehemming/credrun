# Azure Key Vault

credrun can read secrets from Azure Key Vault. There is no login to set up: your browser opens when credrun needs a secret, and you choose
your account.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [Signing in](#signing-in) · [If your organization needs its own app](#if-your-organization-needs-its-own-app) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- A key vault in Azure
- A browser on the same computer as credrun

## Set it up

### 1. Store a secret

In the [Azure portal](https://portal.azure.com), open your key vault, choose **Objects > Secrets**, and then
**Generate/Import**.

### 2. Allow yourself to read it

You need the role **Key Vault Secrets User** for the vault. If the vault uses access policies instead of roles, you
need the secret permission **Get**.

### 3. Tell credrun

Give it the name of your vault:

```bash
credrun provider configure azure --set vault=my-vault
```

Then give the secret a short name:

```bash
credrun secret add azure-database --provider azure --ref "database-password"
```

### 4. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=azure-database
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
| `database-password` | The newest value |
| `database-password/0123456789abcdef0123456789abcdef` | An older version, by its ID |
| `database#password` | One field, if the value is a JSON object |

## Settings

| Setting | When you need it |
| --- | --- |
| `vault` | Always. In Microsoft's clouds for China and the US government, use the whole address, such as `https://my-vault.vault.azure.cn` |
| `tenant` | If you belong to several organizations. It is the tenant's ID or domain, such as `example.com` |
| `client_id` | If your organization does not allow the app that Microsoft provides for developer tools, which is what credrun uses |

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off.
You can write it yourself, too:

```yaml
providers:
  azure:
    enabled: true
    vault: my-vault

default_provider: azure

secrets:
  azure-database:
    provider: azure
    ref: database-password

programs:
  psql:
    secrets:
      PGPASSWORD: azure-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## Signing in

Your browser opens each time that credrun reads secrets from Azure. A program with several secrets asks once, and the next run asks again,
because credrun does not keep the login.

It does not use the login of the `az` command, because it would have to run `az` to get it.

## If your organization needs its own app

Some organizations don't allow the app that credrun uses to sign in. Then an administrator can register one, and you use its ID as
`client_id`. The app needs the platform **Mobile and desktop applications** with the
redirect address `http://localhost`, and the delegated permission `user_impersonation` for Azure Key Vault.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `Forbidden` | You need the role in step 2, or the vault's firewall does not allow your network. A new role can take a few minutes to work |
| `SecretNotFound` | Check the name, and that `vault` is the right one |
| A message with `AADSTS` | Microsoft refused the sign-in, and says why. Often `tenant` or `client_id` helps |
| `no answer in time` | Sign in within two minutes. The browser has to be on the same computer as credrun |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.

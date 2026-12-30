# Password managers

credrun does not store secrets. It reads them from the password manager that you already use. This page shows how to connect each one,
how to write the address of a secret, and what to do when something goes wrong.

You only need the guide for your own password manager. Choose it here:

| Password manager | How you log in | Does credrun keep a login? |
| --- | --- | --- |
| [AWS Secrets Manager](#aws-secrets-manager) | `aws sso login`, or access keys | No. It uses the one that AWS's tools keep |
| [Azure Key Vault](#azure-key-vault) | Your browser opens each time | No |
| [Google Cloud Secret Manager](#google-cloud-secret-manager) | `gcloud auth application-default login` | No. It uses the one that Google's tools keep |
| [Keeper](#keeper) | A one-time token, once | Yes, in a private file |
| [1Password](#1password) | You approve in the app each time | No |
| [Vault and OpenBao](#vault-and-openbao) | `vault login` or `bao login` | No. It uses the one that those tools keep |

To use several, or two accounts with the same one, see [Turn password managers on and off](#turn-password-managers-on-and-off).

## AWS Secrets Manager

**1. Store a secret.** In the [Secrets Manager console](https://console.aws.amazon.com/secretsmanager/), choose **Store a new
secret** and **Other type of secret**. Each key that you add is a field for credrun. For one value without fields, use the
**Plaintext** tab.

**2. Get access.** You need the permission `secretsmanager:GetSecretValue` for the secret. This policy is for every secret
whose name starts with `myapp/`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": "secretsmanager:GetSecretValue",
      "Resource": "arn:aws:secretsmanager:eu-west-2:123456789012:secret:myapp/*"
    }
  ]
}
```

If the secret is encrypted with a key of your own, you also need `kms:Decrypt` for that key.

**3. Log in** with AWS's own tool. credrun uses the same files. `aws configure sso` makes a profile, here called `dev`:

```bash
aws configure sso
```

From then on, this is enough when the login has expired:

```bash
aws sso login --profile dev
```

**4. Tell credrun.** Both settings are optional. Without them, credrun uses your usual profile and its region:

```bash
credrun provider configure aws --set region=eu-west-2 --set profile=dev
```

```bash
credrun secret add aws-database --provider aws --ref "myapp/database#password"
```

| Address | What it is |
| --- | --- |
| `myapp/database` | The whole secret |
| `myapp/database#password` | One field |
| `arn:aws:secretsmanager:eu-west-2:123456789012:secret:myapp/database-AbCdEf#password` | The same by its ARN, which you need for a secret in another account |

**Logins that work:** single sign-on, access keys, and a role (`role_arn`) that starts from either. The keys can be in the
variables `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. As with AWS's tools, `AWS_PROFILE` and `AWS_REGION` choose the profile
and the region, unless you set them here.

**Logins that do not work:** `aws login`, roles that need a code from a device (`mfa_serial`), and `credential_process`, because
that runs another program. credrun always connects to AWS itself, so it ignores `endpoint_url`.

| Message | What to do |
| --- | --- |
| `the AWS login has expired` | `aws sso login --profile dev` |
| `there is no AWS login` | Set up the profile, as in step 3. For keys in variables, set both of them |
| `set region` | Add `region` to the provider, or to the AWS profile |
| `AccessDeniedException` | You need the policy in step 2 |
| `ResourceNotFoundException` | Check the name and the region. Secrets in one region are not visible from another |

## Azure Key Vault

**1. Store a secret.** In the [Azure portal](https://portal.azure.com), open your key vault, choose **Objects > Secrets**, and then
**Generate/Import**.

**2. Get access.** You need the role **Key Vault Secrets User** for the vault. If the vault uses access policies instead of roles, you
need the secret permission **Get**.

**3. Tell credrun** the name of the vault:

```bash
credrun provider configure azure --set vault=my-vault
```

```bash
credrun secret add azure-database --provider azure --ref "database-password"
```

**4. Sign in.** There is nothing to do before you use it. Each time credrun reads a secret from Azure, your browser opens, and you choose
your account. credrun does not keep the login, so a program with several secrets asks once, and the next run asks again. It does
not use the login of the `az` command, because it would have to run `az` to get it.

| Address | What it is |
| --- | --- |
| `database-password` | The newest value |
| `database-password/0123456789abcdef0123456789abcdef` | An older version, by its ID |
| `database#password` | One field, if the value is a JSON object |

| Setting | When you need it |
| --- | --- |
| `vault` | Always. In Microsoft's clouds for China and the US government, use the whole address, such as `https://my-vault.vault.azure.cn` |
| `tenant` | If you belong to several organizations. It is the tenant's ID or domain, such as `example.com` |
| `client_id` | If your organization does not allow the app that Microsoft provides for developer tools, which is what credrun uses |

For a `client_id` of your own, an administrator registers an app. It needs the platform **Mobile and desktop applications** with the
redirect address `http://localhost`, and the delegated permission `user_impersonation` for Azure Key Vault.

| Message | What to do |
| --- | --- |
| `Forbidden` | You need the role in step 2, or the vault's firewall does not allow your network. A new role can take a few minutes to work |
| `SecretNotFound` | Check the name, and that `vault` is the right one |
| A message with `AADSTS` | Microsoft refused the sign-in, and says why. Often `tenant` or `client_id` helps |
| `no answer in time` | Sign in within two minutes. The browser has to be on the same computer as credrun |

## Google Cloud Secret Manager

**1. Store a secret.** In the [Google Cloud console](https://console.cloud.google.com/security/secret-manager), choose your project. If it
asks, enable the Secret Manager API. Then choose **Create secret**.

**2. Get access.** You need the role **Secret Manager Secret Accessor** (`roles/secretmanager.secretAccessor`). You can have it for one
secret, and not the whole project:

```bash
gcloud secrets add-iam-policy-binding database-password --project my-project --member user:you@example.com --role roles/secretmanager.secretAccessor
```

**3. Log in** with Google's own tool. This is not the same login as that of `gcloud auth login`:

```bash
gcloud auth application-default login
```

**4. Tell credrun** the ID of the project:

```bash
credrun provider configure google --set project=my-project
```

```bash
credrun secret add google-database --provider google --ref "database-password"
```

| Address | What it is |
| --- | --- |
| `database-password` | The latest version |
| `database-password/3` | Version 3 |
| `database#password` | One field, if the value is a JSON object |

**Logins that work:** the file from step 3, and the key file of a service account. For another file, set
`GOOGLE_APPLICATION_CREDENTIALS` to its path. credrun does not accept other kinds, such as workload identity, because those can get
a login from another program or address.

| Message | What to do |
| --- | --- |
| `log in (if it has expired, ...)`, or `read login` | Do step 3 again |
| `Permission ... denied` | You need the role in step 2, in the right project |
| `... has not been used in project ... or it is disabled` | Enable the Secret Manager API, as in step 1 |
| A message about a quota project | `gcloud auth application-default set-quota-project my-project` |

## Keeper

This uses Keeper Secrets Manager, which has to be part of your Keeper plan. An administrator turns it on for your role, in the
enforcement policies under **Privileged Access Manager**.

**1. Make an application.** Put the records that credrun needs in a shared folder. In the Keeper Vault, open **Secrets Manager** and
choose **Create Application**. Choose that folder, and let the application only view it. credrun cannot see anything else in
your vault.

**2. Copy the one-time token.** Keeper shows it once. It starts with your region, such as `US:` or `EU:`.

**3. Tell credrun**, and give it the token. It asks for that, so the token does not stay in your shell's history:

```bash
credrun provider configure keeper
```

```bash
credrun provider login keeper
```

```bash
credrun secret add keeper-database --provider keeper --ref "AbCdEfGhIjKlMnOpQrStUv/field/password"
```

**4. That is all.** credrun exchanges the token for a key, and does not ask again. The key is in
`~/.local/state/credrun/login-keeper.json`, which only you can read. Whoever has that file can read what you shared with the
application, so share only what credrun needs.

| Address | What it is |
| --- | --- |
| `AbCdEfGhIjKlMnOpQrStUv/field/password` | A standard field of a record. The first part is the **Record UID**, from the record's details |
| `Database/field/password` | The same by the record's title, which has to be the only one |
| `AbCdEfGhIjKlMnOpQrStUv/custom_field/API Key` | A field that you added, by its label |
| `AbCdEfGhIjKlMnOpQrStUv/field/url[0]` | The first value of a field that has several |

**To move to another computer**, or if the file is lost, add a device to the application in Keeper, and log in with its token. **To take
access away**, remove the device in Keeper, and delete the file.

| Message | What to do |
| --- | --- |
| `credrun has no access yet` | `credrun provider login keeper` |
| `KSM_HOSTNAME is set in the environment` | Something else on this computer uses Keeper too. Unset the variable for credrun. `KSM_TOKEN` is the same, but only when you log in |
| `the login was not accepted` | The token has been used or has expired. Add a device in Keeper to get another |
| `the field has several values` | End the address with `[0]` for the first |
| A message that no record was found | Check that the record is in a folder that you shared with the application |

## 1Password

**1. Turn on the connection.** In the 1Password app, open **Settings > Developer** and turn on **Integrate with other apps**. To approve with
Touch ID, turn it on in **Settings > Security**. The app has to be installed on this computer.

**2. Tell credrun** the name of your account, which is at the top left of the app:

```bash
credrun provider configure 1password --set "account=My Family"
```

```bash
credrun secret add 1password-database --provider 1password --ref "op://Private/Database/password"
```

To get an address, open the item in the app, click the arrow next to the field and choose **Copy Secret Reference**.

**3. Approve.** 1Password asks each time credrun runs, once for each account that the program needs. If you have several accounts, add
a provider for each.

| Address | What it is |
| --- | --- |
| `op://Private/Database/password` | A vault, an item and a field |
| `op://Private/Database/Admin/password` | A field in a section |

Names can have letters, digits, spaces, `-`, `_` and `.`. For any others, use the ID instead. One-time passwords are not supported.

| Message | What to do |
| --- | --- |
| `the 1Password app is not installed` | Install it. On a Mac it has to be in `/Applications` |
| `cannot be sure that this is from 1Password` | credrun checks who signed the app. Install it again from 1Password's own website |
| `1Password did not answer in time` | Unlock the app, and approve within two minutes. Check step 1 |

## Vault and OpenBao

HashiCorp Vault and OpenBao work in the same way. For OpenBao, write `bao` instead of `vault` in the commands.

**1. Store a secret** in the KV engine. This reads the value from the keyboard, so that it does not stay in your shell's history. End
it with Ctrl-D, twice, without a new line:

```bash
vault kv put kv/myapp/database password=-
```

**2. Get access.** This policy allows only reading, and only below `myapp`. The part `data/` is there for version 2 of the engine, and
not for version 1:

```text
path "kv/data/myapp/*" {
  capabilities = ["read"]
}
```

For `credrun import`, use `["create", "read"]`.

**3. Log in**, in the way that your organization uses:

```bash
vault login
```

credrun reads the token that this keeps in `~/.vault-token`. The variables `VAULT_TOKEN` and `BAO_TOKEN` replace it.

**4. Tell credrun** the address of the server:

```bash
credrun provider configure vault --set address=https://vault.example.com:8200
```

```bash
credrun secret add vault-database --provider vault --ref "kv/myapp/database#password"
```

| Address | What it is |
| --- | --- |
| `kv/myapp/database#password` | The mount, the path, and the field, which it always needs |

Write the path as `vault kv get` does, without the `data/` of version 2. credrun finds out which version it is. It reads only the KV
engine, and always the newest value.

| Setting | When you need it |
| --- | --- |
| `address` | Always. It has to start with `https://`, unless the server is on this computer. credrun does not use `VAULT_ADDR` |
| `namespace` | If your organization uses namespaces |

| Message | What to do |
| --- | --- |
| `you are not logged in` | `vault login` |
| `the login does not allow this, or has expired` | Log in again. If that does not help, you need the policy in step 2, or the mount's name is wrong |
| `there is no such secret` | Check the path with `vault kv get` |
| `credrun reads only the KV secrets engine` | The mount has another engine, such as `database` or `ssh` |

## Good to know

These are the same, whichever one you use:

- **credrun reads secrets each time it runs.** After you change a secret in the password manager, the next run has the new
  value. A program that is already running keeps the old one.
- **Give credrun as little access as you can.** It only ever needs to read, except for
  [`credrun import`](common-tasks.md#move-a-env-file).
- **An address can end in `#` and the name of a field**, for a secret that is a JSON object, such as
  `myapp/database#password`. For Vault and OpenBao it always does. Keeper and 1Password have their own way to name a field.
- **`credrun check -v` says what is wrong**, for each secret. It never shows a value.

## Turn password managers on and off

Every password manager is off until you set it up. This lists them:

```console
$ credrun provider ls
NAME       TYPE       ENABLED  DEFAULT
1password  1password  no       no
aws        aws        no       no
azure      azure      no       no
google     google     no       no
keeper     keeper     no       no
vault      vault      no       no
```

`credrun provider configure NAME` asks for each setting of that password manager, and turns it on. Press Enter to leave out a
setting that is optional, or to keep the answer from before. To answer in advance, such as in a script, use `--set`, as the
guides do. Then it asks nothing. None of the settings is secret.

`credrun provider disable NAME` turns one off, and keeps its settings for `credrun provider enable NAME`. credrun never connects to
one that is off, and a program that needs a secret from it does not start.

### Use two accounts

For a second account with the same password manager, choose another name, and say which type it is:

```bash
credrun provider configure aws-production --type aws --set region=us-east-1 --set profile=production
```

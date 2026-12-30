# Password managers

credrun does not store secrets. It reads them from the password manager that you already use.

Each one has a page of its own, with how to set it up, how to write an address, its settings, a complete example, and what to do when something goes wrong. You only need the page for yours:

| Password manager | How you log in | Does credrun keep a login? |
| --- | --- | --- |
| [AWS Secrets Manager](providers/aws.md) | `aws sso login`, or access keys | No. It uses the one that AWS's tools keep |
| [Azure Key Vault](providers/azure.md) | Your browser opens each time | No |
| [Google Cloud Secret Manager](providers/google.md) | `gcloud auth application-default login` | No. It uses the one that Google's tools keep |
| [Keeper](providers/keeper.md) | A one-time token, once | Yes, in a private file |
| [1Password](providers/1password.md) | You approve in the app each time | No |
| [Vault and OpenBao](providers/vault.md) | `vault login` or `bao login` | No. It uses the one that those tools keep |

**To see the commands for yours**, run `credrun cookbook` with its name, such as `credrun cookbook aws`. That works before you have set anything up.

The rest of this page is about all of them.

## Good to know

These are the same, whichever one you use:

- **credrun reads secrets each time it runs.** After you change a secret in the password manager, the next run has the new value. A program that is already running keeps the old one.
- **Give credrun as little access as you can.** It only ever needs to read, except for [`credrun import`](common-tasks.md#move-a-env-file).
- **An address can end in `#` and the name of a field**, for a secret that is a JSON object, such as `myapp/database#password`. For Vault and OpenBao it always does. Keeper and 1Password have their own way to name a field.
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

`credrun provider configure NAME` asks for each setting of that password manager, and turns it on. Press Enter to leave out a setting that is optional, or to keep the answer from before. To answer in advance, such as in a script, use `--set`, as their pages do. Then it asks nothing. None of the settings is secret.

`credrun provider disable NAME` turns one off, and keeps its settings for `credrun provider enable NAME`. credrun never connects to one that is off, and a program that needs a secret from it does not start.

### Use two accounts

For a second account with the same password manager, choose another name, and say which type it is:

```bash
credrun provider configure aws-production --type aws --set region=us-east-1 --set profile=production
```

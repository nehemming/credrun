# AWS Secrets Manager

credrun can read secrets from AWS Secrets Manager. It uses the login that AWS's own tools keep, so if the `aws` command works on your computer, you are nearly done.

**On this page:** [Set it up](#set-it-up) · [Addresses](#addresses) · [Settings](#settings) · [The settings file](#the-settings-file) · [Which logins work](#which-logins-work) · [If something goes wrong](#if-something-goes-wrong)

## What you need

- An AWS account
- [AWS's command-line tool](https://aws.amazon.com/cli/), to log in

## Set it up

### 1. Store a secret

In the [Secrets Manager console](https://console.aws.amazon.com/secretsmanager/), choose **Store a new secret** and **Other type of secret**. Each key that you add is a field for credrun. For one value without fields, use the **Plaintext** tab.

### 2. Allow yourself to read it

You need the permission `secretsmanager:GetSecretValue` for the secret. This policy is for every secret whose name starts with `myapp/`:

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

### 3. Log in

credrun uses the same login as the `aws` command. This makes a profile, which is a saved login with a name. Here it is called `dev`:

```text
aws configure sso
```

When the login expires, this is enough to renew it:

```text
aws sso login --profile dev
```

### 4. Tell credrun

```bash
credrun provider configure aws --set region=eu-west-2 --set profile=dev
```

Then give the secret a short name. This one is the field `password` of the secret `myapp/database`:

```bash
credrun secret add aws-database --provider aws --ref "myapp/database#password"
```

### 5. Give it to a program, and try it

`psql`, the PostgreSQL client, looks for its password in the variable `PGPASSWORD`:

```text
credrun add psql --secret PGPASSWORD=aws-database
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
| `myapp/database` | The whole secret |
| `myapp/database#password` | One field |
| `arn:aws:secretsmanager:eu-west-2:123456789012:secret:myapp/database-AbCdEf#password` | The same by its ARN, which you need for a secret in another account |

## Settings

| Setting | When you need it |
| --- | --- |
| `region` | If your AWS profile does not say which region to use |
| `profile` | If you don't want your usual profile |

## The settings file

After these steps, the file that `credrun edit` opens has this in it. It also has comments, and the password managers that are turned off. You can write it yourself, too:

```yaml
providers:
  aws:
    enabled: true
    region: eu-west-2
    profile: dev

default_provider: aws

secrets:
  aws-database:
    provider: aws
    ref: myapp/database#password

programs:
  psql:
    secrets:
      PGPASSWORD: aws-database
```

The three parts are the password manager, the secret and where it is kept, and the program that gets it.

## Which logins work

**These work:** single sign-on, access keys, and a role (`role_arn`) that starts from either. The keys can be in the variables `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`. As with AWS's tools, `AWS_PROFILE` and `AWS_REGION` choose the profile and the region, unless you set them in credrun.

**These don't:** `aws login`, roles that need a code from a device (`mfa_serial`), and `credential_process`, because that runs another program. credrun always connects to AWS itself, so it ignores `endpoint_url`.

## If something goes wrong

`credrun check -v` tells you what is wrong with each secret, and never shows its value.

| Message | What to do |
| --- | --- |
| `the AWS login has expired` | `aws sso login --profile dev` |
| `there is no AWS login` | Set up the profile, as in step 3 above. For keys in variables, set both of them |
| `set region` | Add `region` to the provider, or to the AWS profile |
| `AccessDeniedException` | You need the permission in step 2 |
| `ResourceNotFoundException` | Check the name and the region. Secrets in one region are not visible from another |

## Next

- [Common tasks](../common-tasks.md): shorter commands, several accounts, and sharing a project with your team.
- [All password managers](../password-managers.md): use several together, or two accounts with the same one.
- [Configuration](../configuration.md): every setting in the file.

# Common tasks

These are the things that people do once their [first secret](../README.md#your-first-secret) works. You can read them in any order.

- [Leave out the word credrun](#leave-out-the-word-credrun)
- [Complete names with the Tab key](#complete-names-with-the-tab-key)
- [Change or remove something](#change-or-remove-something)
- [Set up one program in several ways](#set-up-one-program-in-several-ways)
- [Use different secrets for development and production](#use-different-secrets-for-development-and-production)
- [Set values that are not secret](#set-values-that-are-not-secret)
- [Give a program a file](#give-a-program-a-file)
- [Move a .env file](#move-a-env-file)
- [Share a project with your team](#share-a-project-with-your-team)

## Leave out the word credrun

An *alias* is a short name for a longer command. credrun can make one for each program that you have set up, so that `gh` means
`credrun gh`. Add the line for your shell to its settings file:

| Shell | File | Line |
| --- | --- | --- |
| zsh | `~/.zshrc` | `eval "$(credrun aliases zsh)"` |
| bash | `~/.bashrc` | `eval "$(credrun aliases bash)"` |
| fish | `~/.config/fish/config.fish` | `credrun aliases fish \| source` |

Open a new terminal, and `gh pr list` is enough. Aliases work only when you type a command yourself. A script still has to call `credrun gh`.

## Complete names with the Tab key

Your terminal can finish what you type when you press Tab: commands, options, and the names that you have added. Run this once, with
the name of your shell, `zsh`, `bash` or `fish`, and open a new terminal. [PowerShell](commands.md#credrun-completion) needs a different step.

```bash
credrun completion zsh --install
```

## Change or remove something

If only the value of a secret has changed, change it in your password manager. credrun reads it again each time.

For anything else, open the settings file in your editor:

```bash
credrun edit
```

| To | Do this in the file |
| --- | --- |
| Say that a secret has moved | Under `secrets`, change its `ref` |
| Give a program a different secret | Under `programs`, change the name after the variable |
| Rename a secret | Change its name under `secrets`, and everywhere that `credrun where NAME` lists |
| Take a secret away from a program | Under `programs`, delete the line with its variable |
| Remove a program or a secret | Delete its name, and the lines below it that belong to it |

When you close the editor, credrun checks the file. If there is a mistake, it says where, and you can run `credrun edit` again. Your changes
are saved either way.

It opens `vi`, unless you have chosen another editor in the variable `EDITOR`. For Visual Studio Code, that is
`export EDITOR="code --wait"`.

`credrun add` can give a program more secrets, but it never changes one that is there. `credrun secret add` and `credrun container add` refuse
a name that exists. The [configuration reference](configuration.md) describes everything that the file can have.

## Set up one program in several ways

Perhaps you use the same tool for development and for production, or with two accounts. Give each setup a name of its own, and use
`--run` to say which program it starts. Here, `vault-database` and `aws-database` are secrets that you have already named:

```bash
credrun add tf-dev --run terraform --secret TF_VAR_database_password=vault-database --var TF_WORKSPACE=dev
```

```bash
credrun add tf-prod --run terraform --secret TF_VAR_database_password=aws-database --var TF_WORKSPACE=prod
```

Now `credrun tf-dev plan` and `credrun tf-prod plan` both run `terraform plan`, each with its own secrets, and
`credrun terraform` does not run at all, because nothing has that name. `run` can include the first arguments, as in
`--run "kubectl --context staging"`.

## Use different secrets for development and production

If a secret has a different value in each environment, you can give one name several addresses, and choose between them when you run
the program. Use `credrun edit` to write it like this:

```yaml
providers:
  team:
    type: vault
    address: https://vault.example.com:8200
default_provider: team

secrets:
  api-key:
    environments:
      dev:
        ref: kv/dev/myapp#api-key
      prod:
        ref: kv/prod/myapp#api-key

programs:
  ./deploy.sh:
    secrets:
      API_KEY: api-key
```

`credrun --env prod ./deploy.sh` uses the address for `prod`. If you do not choose, credrun stops and lists them.

## Set values that are not secret

Programs often need ordinary settings too, such as a region. Add those with `--var`, as `TF_WORKSPACE` above, or under `env` in the
file. Only that program gets them, so they don't have to be in `~/.zshrc`.

Never put a secret there, because the settings file is ordinary text. `credrun add` refuses `--var` for a name like a secret, such as `MY_TOKEN`,
unless you use `--plain`.

## Give a program a file

Some programs read their secrets only from a file. For those, you write the file with a gap where each secret goes, and credrun fills in
the gaps when the program runs. This is called a *template*:

```ini
# ~/.config/credrun/app.ini.tmpl
password = {{ secret "database" }}
```

Then name the variable that tells the program where the file is:

```yaml
programs:
  app:
    files:
      APP_CONFIG:
        template: app.ini.tmpl
```

credrun writes the finished file to a private temporary directory, sets `APP_CONFIG` to its path,
and deletes it when the program ends. A template's path is relative to the settings file.

Templates use Go's [template language](https://pkg.go.dev/text/template), with one extra function, `secret`. Write the secret's name out in
full, because the template can't work it out.

## Move a .env file

A `.env` file holds a project's secrets as ordinary text. This command copies them to your password manager:

```text
credrun import --provider NAME --item ITEM --name myapp --program myapp .env
```

It stores every value of the file as a field of a new item, and adds the secrets and the program to your
configuration. The secrets' names begin with `--name`, such as `myapp-api-key` for `API_KEY`.

It works with Vault and OpenBao, where `ITEM` is a mount and a path, such as `kv/myapp`, and with 1Password, where
it is a vault and a title, such as `Private/MyApp`. Without `--provider`, it uses the default. `--program` is
optional.

It never replaces an item in Vault or OpenBao. It does not delete the file: check the result first, then delete it.
Replace any secret that has been on disk, because copies can remain in backups.

## Share a project with your team

Everyone who works on a project needs the same secrets, but each person may keep them in a different place. So a repository can hold a
`.credrun.yaml` that says which secrets its programs need, by name:

```yaml
programs:
  terraform:
    secrets:
      TF_VAR_database_password: myapp-database
```

`credrun init --project` creates one to start from. It is safe to commit. It can have `programs`,
`shared` and `containers` sections, but no `providers` or `secrets`: each person's own configuration says where
`myapp-database` is kept. Its templates have to be inside the project.

credrun uses the nearest project file in the current directory or above it. For the programs it
lists, it replaces your own settings.

You have to approve a project file before credrun uses it, because it could ask for any secret you
have named:

```bash
credrun trust
```

This shows everything the file asks for, with the text of its templates, and marks variables that
commonly make a program run code. Approve only a project you trust: its settings can run its own code
with your secrets, or send them somewhere. Approval covers the exact content of the file and its
templates, so credrun asks again if either changes. It does not cover the programs: if the project lists its own
script, a later change to that script does not need approval. `credrun trust --revoke` withdraws it.

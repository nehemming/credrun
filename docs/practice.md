# Practice run

This lets you try credrun from start to finish without an account, and without any real secrets. You start a small OpenBao server on your
own computer to play the part of your password manager. It keeps everything in memory, so when you stop it, it is gone.

You need [credrun](install.md), [Docker](https://www.docker.com), and a Mac or Linux computer.

With your own password manager, only steps 1 and 2 and the addresses are different.

## 1. Start the practice server

The first command starts the server. The second puts two pretend secrets in it, a token and a password:

```bash
docker run -d --rm --name practice -p 127.0.0.1:8200:8200 -e BAO_DEV_ROOT_TOKEN_ID=practice openbao/openbao:2.7.4
```

```bash
docker exec -e BAO_ADDR=http://127.0.0.1:8200 -e BAO_TOKEN=practice practice bao kv put secret/demo token=open-sesame password=swordfish
```

## 2. Tell credrun about it

The first command is your login for the server. The second creates credrun's settings file, and the third says where the server is:

```bash
export BAO_TOKEN=practice
```

```bash
credrun init
```

```bash
credrun provider configure vault --set address=http://127.0.0.1:8200 --default
```

## 3. Name the secrets

Each secret gets a short name, and an address that says where the server keeps it:

```bash
credrun secret add demo-token --ref "secret/demo#token"
```

```bash
credrun secret add demo-password --ref "secret/demo#password"
```

## 4. Say what a program needs

`printenv` is a small program that prints a variable that it was given, so it is a good way to see what credrun does. This gives it the
token, and a region, which is not secret:

```bash
credrun add printenv --secret DEMO_TOKEN=demo-token --var DEMO_REGION=eu-west-2
```

Your settings file now has this in it. There are also comments, and the password managers that are turned off:

```yaml
providers:
  vault:
    enabled: true
    address: http://127.0.0.1:8200
    namespace:
default_provider: vault
secrets:
  demo-password:
    ref: secret/demo#password
  demo-token:
    ref: secret/demo#token
programs:
  printenv:
    secrets:
      DEMO_TOKEN: demo-token
    env:
      DEMO_REGION: eu-west-2
```

## 5. Look at what you have set up

The first command shows what `printenv` is given. The second shows what uses the secrets called `demo`. Neither one reads a secret:

```console
$ credrun show printenv
NAME         KIND    VALUE        KEPT IN
DEMO_REGION  value   "eu-west-2"  
DEMO_TOKEN   secret  demo-token   vault: secret/demo#token
```

```console
$ credrun where demo
NAME      SECRET      KEPT IN
printenv  demo-token  vault: secret/demo#token
```

## 6. Use it

Check that credrun can read the secret, and then run the program:

```console
$ credrun check -v
ok      vault: secret/demo#token
```

```console
$ credrun printenv DEMO_TOKEN
open-sesame
```

credrun read the token from the server and gave it to `printenv`. Nothing saved it on your computer.

## Finish

The [Docker](docker.md) and [Go](go.md) guides continue from here, so keep the server if you want to try those. When you have
finished, stop it:

```bash
docker stop practice
```

The names that you added are still in your settings. To remove them, use `credrun edit`. Then
[connect your own password manager](password-managers.md).

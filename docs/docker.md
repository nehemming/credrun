# Docker

A container often needs a password, and the usual ways to give it one leave that password in the image, in a file, or where
`docker inspect` shows it. credrun gives it straight to the container instead.

`docker` runs many different things, so credrun does not give secrets to `docker` itself. It gives them to particular
containers: those made from an image, or by the Compose file in a directory. Any other `docker` command runs as if credrun
were not there, and reads no secrets.

A container finds each secret in a file in `/run/secrets`. credrun does not put them in the container's variables,
because `docker inspect` shows those. Many public images accept the path of such a file in a variable whose name ends in
`_FILE`.

These examples continue from the [practice run](practice.md), so do that first. They cover:

- [One container](#one-container)
- [Your own Dockerfile](#your-own-dockerfile)
- [Compose](#compose)
- [Things to know](#things-to-know)

## One container

Say which image gets which secrets. `--var` sets a variable that is not secret, here the path of the file:

```bash
credrun container add demo-db --image postgres --secret password=demo-password --var POSTGRES_PASSWORD_FILE=/run/secrets/password
```

Now use `docker run` as usual, with any of its options:

```bash
credrun docker run -d --rm --name demo-db postgres:17-alpine
```

Connect with the password, to see that it works. The container has the secret, so this does not need credrun:

```bash
docker exec demo-db sh -c 'sleep 5; PGPASSWORD=$(cat /run/secrets/password) psql -h "$(hostname)" -U postgres -c "select 1"'
```

Stop the container. With `--rm`, that also deletes it, and its copy of the secret:

```bash
docker stop demo-db
```

credrun does this in the way that `docker run` does: it makes the container, copies the secrets into it through a pipe, and
turns into `docker start`. It does not support `--sig-proxy` and `--detach-keys`, or `--read-only`, because Docker cannot copy a
file into such a container.

If two entries are for the same image, choose one: `credrun --profile demo-db docker run postgres`.

## Your own Dockerfile

An image that you build yourself works in the same way. In a new directory, write a `Dockerfile`. This one prints how long the
password is, and does not run as root:

```dockerfile
FROM alpine:3.20
USER nobody
CMD ["sh", "-c", "wc -c < /run/secrets/password"]
```

```bash
docker build --tag demo-app .
```

The secret is not in the image. Say what containers made from it get, and run one:

```bash
credrun container add demo-app --image demo-app --secret password=demo-password
```

```console
$ credrun docker run --rm demo-app
9
```

If a step of the build itself needs a secret, such as a token to download packages, that is in
[Things to know](#things-to-know).

## Compose

In a new directory, write a `compose.yaml`. The first `secrets` gives the container the secret, and the last says which
variable Compose takes it from:

```yaml
# compose.yaml
services:
  db:
    image: postgres:17-alpine
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/db_password
    secrets:
      - db_password

secrets:
  db_password:
    environment: DB_PASSWORD
```

Tell credrun which secret that is, for the Compose file in this directory. It finds the variable's name itself:

```bash
credrun container add demo-compose --compose "$PWD" --secret db_password=demo-password
```

Start it:

```bash
credrun docker compose up -d --wait
```

```bash
docker compose exec db sh -c 'sleep 5; PGPASSWORD=$(cat /run/secrets/db_password) psql -h db -U postgres -c "select 1"'
```

Stop it, and delete the container with its copy of the secret:

```bash
docker compose down
```

credrun recognizes the directory, and not the project's name. Another project cannot get your secret by using the same
name.

To share this with others, put it in a [project file](common-tasks.md#share-a-project-with-your-team) next to `compose.yaml`. Each person says for
themselves where `myapp-database` is kept:

```yaml
# .credrun.yaml
containers:
  myapp:
    compose: .
    secrets:
      db_password: myapp-database
```

## Things to know

- The container keeps the secret when it restarts. Docker stores it on disk with the container, until you remove the
  container.
- If a secret changes, make the container again. For Compose, that is `credrun docker compose up -d --force-recreate`,
  because it does not notice the change.
- Compose gets a secret in its environment, and only for `up`, `run`, `create` and `watch`.
- An approved image name is all that `docker run` needs. Give secrets only to images that you trust.
- To give `docker` itself a secret, set it up as a program with another name. For one step of a build, that is
  `credrun add build-app --run "docker build" --secret API_TOKEN=NAME`, and then
  `credrun build-app --secret id=token,env=API_TOKEN .`

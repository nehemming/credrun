# Security

credrun handles your secrets, so you should be able to find out exactly what it does with them. This page is for that. It also lists what
credrun cannot protect you from. The [README](../README.md#is-it-safe) has a short version.

To report a security problem, see [SECURITY.md](../SECURITY.md).

## What credrun does

- It passes secrets only in a program's environment, in files in a container, or in private files when you ask for
  those. It never puts them in command arguments, messages or logs.
- It does not store or cache secrets. It keeps a login of its own only for Keeper.
- It reaches password managers only with code that is compiled in. For Keeper and 1Password, that is their official SDK. For the
  others, it is their documented web API. It never gets a secret or a login from a command found in your `PATH`.
- It gets little code from others, because each piece is one more to trust: a program has 15 modules, and 10 of them are for
  1Password's SDK. `make deps-check` fails if there is a new one.
- It sends a login only over an encrypted connection, except to a Vault or OpenBao server on this computer. It sends the logins of
  AWS, Azure and Google Cloud only to addresses that belong to them, whatever a file says. It does not follow a server that sends
  it to another address.
- It holds secrets only for the moment between reading them and starting your program. Then credrun turns into your
  program, which discards everything credrun had in memory. If a program needs files, another credrun process waits to
  delete them, and that one never has the secrets.
  Windows cannot turn one process into another, so there credrun holds the secrets until your program
  ends.
- It gives secrets only to a program you name as it is configured. `credrun ./gh` does not get the
  secrets of `gh`.
- `make` and the releases build the macOS program with the hardened runtime, so variables such as `DYLD_INSERT_LIBRARIES`
  cannot load other code into it. A copy built in another way lacks this. One side effect
  is that macOS removes `DYLD_` variables before your program starts.
- It stops waiting if a password manager does not answer within two minutes.

## 1Password

1Password needs more care, because its SDK loads a library from the 1Password app, and because an approval lets a process read the
whole account:

- credrun reads the secrets in a helper process, which ends as soon as it has answered, before your program starts. If you stop
  credrun, or it is killed, the helper ends too. `credrun check` never takes secrets out of the helper.
- It first checks where the library came from, and stops if it is not sure:
  - On macOS it needs a valid Apple Developer ID signature from 1Password. The app has to be in
    `/Applications`.
  - On Windows it needs a valid signature with the identity that Microsoft gave to 1Password.
  - On Linux the library is not signed, so only root may be able to change it or the directories it
    is in. That is how packages install it.

## What it cannot do

- Go cannot reliably wipe a secret from memory. That is why credrun ends each process that has held
  one, instead of claiming to clear it.
- The program, and every program it starts, can read the secrets it is given. Other programs
  running as you may be able to as well. Give tokens as few permissions as you can.
- Logins that other tools keep, such as `~/.vault-token`, are files that every program you run can read. Use logins that
  expire soon.
- To sign in to Azure, it opens your browser with the system's own program, in `/usr/bin`. It cannot check which browser that is.
- On Linux, `LD_PRELOAD` can load other code into credrun. The 1Password helper removes it, but cannot protect the
  process that starts it.
- credrun does not hide secrets that the program itself prints.
- If credrun is killed with `kill -9`, crashes, or the machine loses power, files made from templates stay
  in the temporary directory, in a folder whose name starts with `credrun-`.
- It finds the program you name in your `PATH`, as a shell does, and does not check who made it. That includes `docker`.
- It cannot protect you from harmful software that already runs as you, which could replace credrun.

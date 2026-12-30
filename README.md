# Allience Frontier Vault (`afv`)

Use **1Password from the command line with one login** and nothing of theirs installed: no
desktop app, no browser extension, no `op`, no approval prompt per secret. `afv` is one static
binary. You give it a service account token once; it pulls the vaults into its own encrypted
store, and from then on every read is local.

```sh
afv login                                   # once
afv ls github                               # titles, categories, websites
afv get GitHub/password | wl-copy           # one value
afv run -e TOKEN=GitHub/token -- ./deploy   # secrets in the environment, hidden in the output
afv set Dev/Stripe/password --generate      # created · updated · unchanged
```

Independent project, not affiliated with 1Password.

## Why

- **One login.** A service account token does not lock, expire with a session or ask for a fingerprint.
- **Fast.** Reads open one local file. They need no network and use none of your
  [request quota](https://www.1password.dev/service-accounts/rate-limits) (1,000 a day on
  Individual and Families plans).
- **Idempotent.** Every command can be repeated. `pull` makes one request when nothing changed and
  leaves the store untouched; `set` writes only a different value; `--generate` fills a field once.
- **Safe to hand to an agent.** `ls` and `show` never print a secret, and `run` replaces secrets
  in the output of the command.

## Quick start

1. In 1Password, move what you want to use into a vault you created. Service accounts
   [cannot open](https://www.1password.dev/sdks/concepts) the built-in Personal, Private or Employee vault.
2. On 1password.com, go to **Developer → Service Account**, create one, and give it that vault:
   *Read Items*, plus *Write Items* if you want `afv set`. Copy the token.
3. Install and log in (Linux or macOS, [Go](https://go.dev/dl) 1.26+ to build):

```sh
git clone https://github.com/VeigaPunk/allience-frontier-vault
cd allience-frontier-vault
./install.sh          # ~/.local/bin/afv; also --fetch-go, --check, --dry-run, --uninstall
afv login             # paste the token
```

## Commands

| Command | What it does |
| --- | --- |
| `afv login` | Store the token (hidden prompt or stdin) and pull. Again with a new token: replace it. |
| `afv pull [--full]` | Fetch what changed, drop what is gone. `--full` fetches everything again. |
| `afv ls [QUERY…] [--json]` | List items. Every word must match the title, vault, category, website or a tag. |
| `afv show ITEM [--json]` | Fields of an item. Secrets show as `••••••••`, or `null` in JSON. |
| `afv get REF` | Print one value. A one-time password prints its current code. |
| `afv run [-e NAME=REF]… [--env-file FILE]… -- CMD` | Run `CMD` with secrets in its environment. |
| `afv set VAULT/ITEM/FIELD` | Write a value from a hidden prompt or stdin; creates the item or field if needed. |
| `afv set … --generate`, `--rotate` | Generate the value: only if the field is empty, or always. `--length N`, default 32. |
| `afv status [--json]` | What is stored and how old it is. |
| `afv logout` | Delete the token, the store and the key. |

A `REF` is `ITEM` (its password), `ITEM/FIELD`, `VAULT/ITEM/FIELD` or a 1Password reference,
`op://VAULT/ITEM/[SECTION/]FIELD`. Names ignore case; IDs always work, also for names with a `/`.
A name that fits more than one thing is an error that lists the IDs. `ITEM/notes` is the note.

`run` also resolves every `op://` value it finds in the environment and in env files, so files
written for `op run` work as they are. On a terminal `afv` becomes the command. Otherwise it
filters the output; `--no-mask` turns that off.

Exit codes: `0` ok · `1` failure · `2` usage · `3` not logged in · `4` 1Password refused or is
unreachable · `6` not found or ambiguous · `75` another `afv` is writing. `run` returns the exit
code of the command, `126` or `127` if it cannot start.

Reads show the last pull. To keep it fresh, run `afv pull` from cron or a systemd timer.

## Android app

[**Download afv for Android**](https://github.com/VeigaPunk/allience-frontier-vault/raw/main/android/afv-0.1.1-arm64-v8a.apk)
(64-bit ARM, Android 11 or newer). It is the same program with a screen in front of it: connect once
with the token, then search, copy, show one-time codes, and create or change logins. No third-party
libraries beyond those of `afv` itself.

- The key of the store is sealed by the phone's secure hardware and opens with your fingerprint,
  face or screen lock. It is never written in clear.
- The vault locks when the screen turns off and after a minute in another app. Locking ends the
  process that held the decrypted data.
- A copied secret leaves the clipboard after a minute, while Android lets the app run. Screenshots
  and the app switcher show nothing.
- It does not fill in passwords in other apps; copy and paste them.

To install, open the download on the phone and allow your browser to install apps when Android asks.
To check the file first, compare it with its
[SHA-256](android/afv-0.1.1-arm64-v8a.apk.sha256). Every version is signed with the certificate
`ee529faafeffbf35937f2fb5bd421ec74fe8c91b89c18082fd7230e5e2102a32`, so updates install over the old one.

<img src="android/docs/item.png" width="260" alt="A login in the app: username, hidden password, one-time code and website">

To build it, with the Android SDK, NDK 29 and Go: `cd android && gradle assembleRelease` (Gradle 8.13+,
JDK 17+). `-Pabis=x86_64` builds for an emulator. The APK has to be signed before it installs.
[`bridge.go`](bridge.go) is how the app talks to `afv`.

## iPhone app

[`ios/`](ios) holds the same app for iPhone and iPad (iOS 16 or newer), around the same program. The `iOS` workflow
builds an unsigned IPA to sideload with SideStore, AltStore or Sideloadly. It differs from the Android app where iOS does:

- The key of the store lies in the Keychain, on this device only, and opens with Face ID, Touch ID or the passcode.
  Turning the passcode off deletes it.
- `afv` runs inside the app, because iOS starts no other programs. The vault locks when the phone locks and 25 seconds
  after you leave the app.
- iOS removes a copied secret after a minute by itself, and it does not travel to your other devices. The app
  switcher shows only the logo. iOS has no way to forbid screenshots.

## How it works

```mermaid
flowchart LR
    T[token] -->|login| P
    O[(1Password)] <-->|"pull · set"| P[afv]
    P -->|AES-256-GCM| S[("store")]
    S --> R["ls · show · get · run"]
```

`pull` compares the content version of each vault, lists only vaults that changed, and fetches
only items whose time differs. The store is replaced by a rename, so a reader never sees half of
it and a failed pull changes nothing. An item that cannot be read keeps its previous copy and is
tried again next time.

1Password publishes no HTTP API for service accounts, so `login`, `pull` and `set` use its
official [Go SDK](https://github.com/1password/onepassword-sdk-go), compiled into the
binary. That is most of its 27 MB, and starting it takes a few seconds. Reads never load it.

| File | Contents |
| --- | --- |
| `${XDG_DATA_HOME:-~/.local/share}/afv/store` | token and items, AES-256-GCM |
| `${XDG_CONFIG_HOME:-~/.config}/afv/key` | the key, mode `600` |

## Security

No prompts means that **whoever can run programs as you can read these vaults**. The encryption
protects a copy of the store without the key, such as a backup of `~/.local/share`; it does not
protect against malware in your session. So:

- give the service account only the vaults you need here, and read access unless you use `set`;
- keep the disk encrypted;
- if the machine is lost, revoke the service account on 1password.com **and** change the
  passwords: the store stays readable offline.

Masking in `run` catches a secret printed as it is, not one that the command encodes or cuts.
Values shorter than four characters are not masked.

## Limitations

- Linux, macOS, Android and iOS. The tests run on Linux and macOS; Windows is not supported.
- Files and documents attached to items are not pulled. Passkeys are not available through the SDK.
- 1Password refuses `set` on an item with field types that its SDK does not support.
- There is no delete. Do that in 1Password; the next `pull` follows.

## For agents

[`skill/afv/SKILL.md`](skill/afv/SKILL.md) teaches Claude Code and similar tools to use `afv`
without printing secrets. In Claude Code, install it as a plugin:

```
/plugin marketplace add VeigaPunk/ds4cc-marketplace
/plugin install allience-frontier-vault@ds4cc
```

Then run `/allience-frontier-vault:setup`. Claude builds and installs `afv` from the source in the
plugin, also on a machine without Go, and you type the token in your own terminal. The plugin has:

- **the `afv` skill**, which finds items and uses secrets through `afv run`;
- **the `setup` skill**, which installs or updates `afv`;
- **a guard**, a hook that asks you before Claude runs a command that would print a secret, such as a
  bare `afv get`, or opens the store or its key. It catches mistakes; it is not a sandbox.

For other agents, copy the `skill/afv` folder into their skills directory.
[PRIVACY.md](PRIVACY.md) says what is read, sent and stored.

## Development

```sh
go vet ./... && go test -race ./...   # hermetic: an in-memory 1Password
./install_test.sh && ./hooks/guard_test.sh
```

MIT.

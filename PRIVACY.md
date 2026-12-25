# Privacy

`afv` and its Claude plugin are published by VeigaPunk. The author runs no server and
receives no data: there is no telemetry, analytics or crash reporting.

- **What it reads.** The items in the 1Password vaults that you give to your service account.
- **Where it sends data.** Only to 1Password, through its official SDK, when you run `login`,
  `pull` or `set`. A command that you start with `afv run` receives the secrets you name and can
  send them where it likes.
- **What it stores.** The service account token and a copy of the items, encrypted with
  AES-256-GCM, in `~/.local/share/afv/store`, and the key in `~/.config/afv/key`. They stay until
  you run `afv logout`, which deletes both.
- **On Android** the store is in the app's private storage, and its key is sealed by the phone's
  secure hardware. Both are left out of backups. Logging out or uninstalling deletes them.
- **What Claude sees.** The output of the commands it runs: titles, field names, usernames,
  websites and other values that are not secret. The skill tells Claude not to print secrets, a
  hook asks you before a command that would, and `afv run` masks them in output. The hook runs on
  your machine and sends nothing. A secret that is printed anyway becomes part of the conversation,
  which Anthropic handles under its own privacy policy.

Questions: <https://github.com/VeigaPunk/allience-frontier-vault/issues>

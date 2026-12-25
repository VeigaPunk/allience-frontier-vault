---
name: setup
description: >
  Install, update or log in to the afv command that this plugin uses for 1Password. Use when the
  user asks to set up afv, or when afv is not found, outdated or not logged in.
license: MIT
compatibility: Linux or macOS.
---

# Set up afv

Do only the steps that are missing.

1. **Check.** `command -v afv || ls ~/.local/bin/afv`, then `afv status`.
2. **Install or update.** Tell the user that this builds `afv` from the source in the plugin and
   puts it in `~/.local/bin`. Give the command up to 10 minutes.

   ```sh
   sh "${CLAUDE_PLUGIN_ROOT}/install.sh"
   ```

   If it says that Go is missing, use `sh "${CLAUDE_PLUGIN_ROOT}/install.sh" --fetch-go`. It
   downloads Go from go.dev (70 MB), checks it, and deletes it after the build. Nothing else is
   installed.
3. **PATH.** If `~/.local/bin` is not on `PATH`, call `~/.local/bin/afv` by its path and show the
   user the line to add to their shell configuration. Do not edit that file unless they ask.
4. **Log in**, when `afv status` exits with 3. Never ask for the token in the conversation.
   - The user needs a 1Password service account. On 1password.com: **Developer → Service Account**,
     with *Read Items* on a vault they created, and *Write Items* only to create or rotate
     credentials. Service accounts cannot open the built-in Personal, Private or Employee vault.
   - Ask them to run `afv login` in a separate terminal and paste the token at the hidden prompt.
   - On a remote machine without a terminal, such as a cloud session, they can set
     `OP_SERVICE_ACCOUNT_TOKEN` as a secret of that environment. When it is set, run
     `printf %s "$OP_SERVICE_ACCOUNT_TOKEN" | afv login`.
5. **Confirm.** `afv status` and `afv ls`. Report the number of items, not a list of all of them.

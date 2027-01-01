# Quark Privacy Policy

Last updated: 2027-01-01

Quark is a local-first HTTP client. This policy explains what data Quark stores, where it is kept, when it leaves your machine, and how you can delete it. Quark is open source (MIT). The project has no cloud service, no accounts, and no telemetry.

## 1. What Quark stores locally

Quark keeps its data in a SQLite database under `~/.quark` on your computer. That data includes:

- Collections, requests, folders, and environments you create.
- Request history and responses, including headers and bodies.
- Credentials you enter for a request or environment: bearer tokens, API keys, basic-auth passwords, OAuth 2 client secrets and tokens, and client certificates with their private keys.
- Backups of the database, written to `~/.quark/backup/`.

**Credentials are stored unencrypted.** Quark does not encrypt the database or its backups. On Linux and macOS, files and folders are created with owner-only permissions (`0600` for files, `0700` for directories), so other user accounts on the same machine should not be able to read them. On Windows, access follows the default permissions of your user profile. Anyone with access to your user account, or to a copy of these files, can read the credentials. Full-disk encryption and a locked user account are your main protection.

## 2. Exports

Quark can export collections and requests as cURL, Postman, HAR, or YAML files. **Exports can include credentials** and request bodies. Review an export before you share it, store it in a shared repository, or upload it anywhere.

## 3. When data leaves your machine

Quark sends data over the network only in these cases:

- **Your requests.** When you send a request, Quark sends it directly from your machine to the URL you specified, including any headers, tokens, and bodies it contains. What the receiving server does with that data is governed by that server's own policies.
- **Update checks.** Quark periodically checks public release metadata on GitHub and the npm registry to tell you when a newer version exists. These checks are plain requests for public release information. Quark downloads a new release only when you run the update command.

Quark does not send analytics, crash reports, usage statistics, or your collections, history, or credentials to the project or to any third party.

## 4. Retention and deletion

Quark keeps data until you delete it. To remove everything Quark has stored, delete the `~/.quark` directory. Uninstalling the application does not delete this directory. Individual requests, collections, environments, and history entries can be deleted from within Quark.

## 5. Children

Quark is a developer tool and is not directed at children.

## 6. Changes to this policy

Changes are made in this file in the project repository. The date at the top shows the last update.

## 7. Contact

Questions about this policy can be raised at https://github.com/crazy-vedic/Quark/issues.

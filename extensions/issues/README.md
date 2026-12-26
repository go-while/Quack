# Issues & Pull Requests

A [Quack](../../README.md) extension that lists issues and pull requests, shows their checks, checks them out and creates them. It works with GitHub, GitHub Enterprise and GitLab. It is not part of the Quack binaries.

Open the command palette, choose **Extensions: Load Folder** and enter the path of this folder. Then choose **Issues & Pull Requests: Show Pull Requests**.

- It reads the project's remotes and prefers `upstream`, then `origin`. **Choose Repository** picks another one. For a server that it doesn't know, it asks once what runs there.
- Public projects on github.com and gitlab.com need no login. **Sign In** offers a login that `gh` or Git already has, or asks for a token.
- An issue opens with all of its replies, each under its author. GitLab only shows replies after you sign in.
- **Check Out** fetches into a branch named `pr/<number>` and never overwrites commits that only you have.
- **Create Pull Request** offers Quack's push review first if the branch isn't up to date on the server. Quack then shows what it sends and as whom.

## Tokens

| Service | What the token needs |
|---|---|
| GitHub, other people's public repositories | A classic token with `public_repo`. Fine-grained tokens can't open pull requests there. |
| GitHub, your own repositories | A fine-grained token that can read Issues, Checks and Commit statuses, and write Pull requests |
| GitLab | `read_api` to read, `api` to create merge requests |

## Add a service

Write a file like [github.ts](src/providers/github.ts) that implements `Provider`, then add it to `services` in [repository.ts](src/repository.ts) and to `accounts` in [quack.json](quack.json). Test it with `quack-ext test .`.

Not yet supported: merging, reviews and comments.

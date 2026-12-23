gh-migrate is a gh extension for creating consistent PRs across multiple repositories. Verify the prompt subcommand from this checkout against a repository you can write to. Pass it as an argument. The command opens a PR there.

```sh
verify() { go run ./app prompt "create node.js gitignore" --repo "$1"; }
verify owner/repo
```

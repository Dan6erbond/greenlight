# Greenlight

Greenlight is a desktop app that turns your open GitHub pull requests and GitLab merge requests into review dashboards. It shows how much is left to review, which pull requests need you, and what changed since your last review.

![A repository page in Greenlight, listing pull requests with their review progress](docs/assets/repo-page.png)

## Features

- **Dashboards** that group repositories from GitHub and GitLab, in two modes: "Reviewing" for other people's pull requests and "My PRs" for your own.
- **Review progress** per pull request, per stack and per dashboard, counted in lines and files you have marked as viewed, with an estimate of the reading time left.
- **Stacks**: pull requests that build on each other are grouped and shown in order.
- **File categories** such as tests, each with its own color, set for the whole app, a dashboard or a single repository. A category can count as progress, so its files fill the progress before you view them, as deleted files always do.
- **Repository pages** for any repository, outside of a dashboard.
- **Filters and sorts** such as "Needs my review" and "Quick wins", remembered per dashboard.

## How it finds your accounts

Greenlight reads the logins of the [GitHub CLI](https://cli.github.com/) (`gh`) and the [GitLab CLI](https://gitlab.com/gitlab-org/cli) (`glab`). Every server you are logged in to there, including GitHub Enterprise and self-hosted GitLab, shows up with its accounts. Greenlight only reads from the providers, with one exception: on GitHub, the "Mark files viewed" button of a pull request or a stack ticks "Viewed" there for the files Greenlight already counts as viewed.

## Building

Greenlight is built with [Wails v3](https://v3.wails.io/), a Go backend with a React frontend. You need:

- Go 1.26 or newer
- Node.js with [pnpm](https://pnpm.io/)
- the Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`

Then build the app:

```sh
wails3 build
```

The binary lands in `bin/`.

### Environment variables

- `GREENLIGHT_DATA_DIR` sets the folder for the local database, for example to try things without touching your real data.
- `GREENLIGHT_ENABLED_PROVIDERS` limits the providers, for example `gitlab` to leave GitHub out.

## License

[MIT](LICENSE)

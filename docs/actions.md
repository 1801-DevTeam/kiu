# Actions, runners and deploys

Nothing is registered in kiu. Workflows and runners are set up on GitHub, as always: kiu reads
them and shows them in three boxes at the bottom of the screen (key `4` shows only these, and
your agents). It never starts, stops or changes one.

| Box | What it shows | What to set |
|-----|---------------|-------------|
| **Actions** | jobs running or waiting now | nothing |
| **Runners** | your own machines that run the jobs | nothing for an organisation, `runner_repos` for a single repository |
| **Release / deploy** | how the last deploy of each repository went | `deploy_workflow`, and `deploy_repos` for the exceptions |

Change the settings with `o` in the live screen, or in the [config file](options.md).

## Actions

```
running  site  tests · fix-contact-form   2m
queued   app   deploy · main              40s
```

Each line is a workflow run that has not finished: its status, the repository, the workflow and
the branch, and for how long. A finished run leaves the box. `queued` for a long time usually
means that no runner is free or online: look at the Runners box.

kiu watches the repositories with a push in the last `active_days` (3), those with open pull
requests and those in `deploy_repos`.

## Runners

```
idle     my-org       build-1
busy     my-org       build-2
offline  my-org/game  mac-mini
```

| Status | Meaning |
|--------|---------|
| `idle` | online, waiting for a job |
| `busy` | running a job |
| `offline` | GitHub cannot reach it: check the machine or the runner service |

Only self-hosted runners appear: the machines of GitHub (`ubuntu-latest`, `macos-latest`)
cannot be listed. A runner is registered on GitHub, under Settings > Actions > Runners, either on
an organisation or on one repository:

- **On an organisation**: kiu finds it by itself, for every organisation in `owners`. You must be
  an owner of the organisation, and the GitHub CLI needs a permission that its normal login does
  not ask for: `gh auth refresh -h github.com -s admin:org`. It also allows changes to the
  organisation; kiu only reads, but every program that uses your `gh` login gets it.
- **On one repository**: add the repository to **Runner repos** in the options, or to the config
  file. You must be an admin of it.

```toml
runner_repos = ["my-org/game", "you/side-project"]
```

**The box does not appear?** There are no self-hosted runners, or GitHub denies access to them.
See what GitHub answers with `gh api orgs/my-org/actions/runners`, or with
`gh api repos/my-org/game/actions/runners` for a repository. `runners = false` turns the box off.

## Deploys

The **Release / deploy** box appears once you say which workflow deploys.

`deploy_workflow` is the workflow file that deploys most of your repositories, from their
default branch. `deploy_repos` lists the exceptions, each as `owner/repo: file`, with
`@branch` when it deploys from another branch, or `@*` when it runs on any branch or tag:

```toml
deploy_workflow = "deploy.yml"
deploy_repos = ["my-org/site: publish.yml", "my-org/app: deploy.yml@production", "my-org/tool: release.yml@*"]
```

```
deployed   site  Fix the contact form                                   2h
deploying  app   Faster search (#12)                                    1m  production
released   tool  Faster start                                           3d  v1.2.0
never      new   deploy.yml has never run on main
missing    old   no depoly.yml here: check deploy_repos in the options
```

The first word is how the last run went:

| Status | Meaning |
|--------|---------|
| `deployed`, `released` | it worked |
| `deploying`, `releasing` | it is running or queued |
| `failed` | it failed: `enter` opens the run on GitHub |
| `cancelled` | somebody, or a newer run, stopped it |
| `never` | the workflow has not run on that branch yet |
| `missing` | the file you gave in `deploy_repos` is not in that repository |
| `unknown` | it was skipped, or kiu could not tell |

Then come the repository, what went out, how long ago, and the branch or tag when it is not
the default branch.

A pull request is ready to merge only if the last deploy of the branch it goes into worked:
running, failed, cancelled, never run and unknown all hold it. With `@*` the last run on any
branch or tag counts, for every pull request. `missing` holds nothing.

Workflows with `release` in their file name read `released`: they publish a program rather
than a site. A repository listed in `deploy_repos` is shown even when nothing was pushed in
the last `active_days`. When it deploys from one other branch, that deploy does not hold the
pull requests into the rest.

[Back to the README](../README.md)

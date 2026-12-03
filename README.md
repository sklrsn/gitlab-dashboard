# gitlab-dashboard

A read-only, Blue Ocean–style pipeline dashboard for self-hosted GitLab. It shows top-level pipelines for a group or project. Expanding a pipeline shows the child pipelines and downstream (multi-project) pipelines it started, to any depth.

- **One static binary.** The UI, fonts and icons are embedded. It needs nothing at runtime except network access to GitLab.
- **GitLab is the only data source.** No database. Answers are reused for a few seconds so many open browsers don't multiply load on GitLab.
- **Read-only.** Every pipeline links to GitLab, where people run, retry or cancel pipelines with their own permissions.

## How the views work

| View | What's listed |
|---|---|
| Project (`?project=group/app`) | Every pipeline in the project except same-project child pipelines (`source=parent_pipeline`), which appear under their parent. Pipelines triggered from another project show a "triggered by" link. |
| Group (`?group=platform`) | Newest pipelines across the group's most recently active projects (subgroups included, `GROUP_FANOUT_LIMIT`, default 50), merged by pipeline ID. Downstream pipelines whose parent is in the same group are nested under that parent rather than listed twice. The group view shows at most 100 rows; pick a single project to page further back. |
| Expanded row | Child pipelines, named by `workflow: name` or else by the trigger job that started them. Also shows trigger jobs that haven't started a pipeline yet (manual/skipped), and a "limited" row for downstream pipelines in projects the token can't read. |

The title bar shows the chosen group or project's GitLab name; click it to switch to another one.

### Counts and failing stages

Above the list, tiles count the top-level pipelines in the selected **range** (last 24 hours by default; also the last hour, 6 hours, 12 hours, 7 days, 30 days, or the last 100 pipelines): Pipelines (with pass rate), Passed, Failed, Canceled, and Running / other. Click Passed, Failed or Canceled to filter the list. The branch/tag filter applies to the counts; the status filter doesn't. Child pipelines count under their parent.

**Where pipelines fail** ranks the stages that failed in those failed pipelines, by stage or by pipeline and stage, with the pipelines each stage failed in. A failed pipeline counts once for each stage that failed; allowed failures don't count. The counts use the stage results GitLab returns with each pipeline, so they cost no extra GitLab calls.

Click a row to see the **failed jobs** in that stage, ranked by how many pipelines each failed in; click a job to see those runs with a link to the job log. Parallel jobs (`e2e 2/4`) and matrix jobs fold into one row that shows how many shards or variants failed, and trigger jobs are marked. A pipeline can fail in several jobs, so job counts can add up to more than the stage count. Allowed failures and retried attempts don't count. Jobs load when you open a row: two GitLab calls per failed pipeline, for the newest 20, cached (longer for pipelines that finished a while ago). The Pipelines toggle shows the failed pipelines instead. Open a failed **trigger job** to see **where its child pipelines failed**: the stages and jobs that failed in the pipelines it started, and on each run a line like "child #74700 failed in unit-test › pytest-unit" linking to the child and the job log. A child that only failed through its own trigger job is followed down to where a real job failed (up to 3 levels). This reads each child's failed jobs when you open the trigger job (two calls per child, cached, at most 60 per row); a child in a project the token can't read shows as a link only. The range only limits the counts and grouped views; the flat list still pages back with "Load more".


### Merge requests

The **Merge requests** section counts the merge requests that ran pipelines in the range, by **target branch**: how many there are, how many are passing, failing, or still running, and how many pipelines they ran. A merge request is failing when its latest pipeline in the range failed, so one fixed by a later push counts as passing. Branches with the most failing merge requests come first. Click a branch to list its merge requests, failing first, with their source branch, latest status and run count; for each failing one it says where the latest pipeline failed (stage › job, and for a trigger job, the stage and job in the child pipeline). With a branch filter set, the section shows merge requests from or into that branch (their pipelines run on `refs/merge-requests/...`, so an exact ref match would show none). The counts reuse the pipelines and merge request lookup the dashboard already reads; where they failed is read when you open a branch. A merge request the token can't read is listed under "unknown target".

**Failures before passing** shows how merge requests got to green. Of the merge requests passing now: how many passed on the first try, how many needed retries, how many failed tries those had before their latest passing pipeline, and the average. Below that, the stages that failed in those tries are ranked; a trigger stage (like `workflows`) counts as the stage that failed in the child pipeline it started. The branch table adds the average for each target branch, and each merge request lists its tries oldest first, e.g. `#741 unit-test › pytest-unit → #752 passed`. Only tries in the selected range count, so a merge request that started before the range shows just its later tries. The counts need no extra calls; following trigger stages into child pipelines reads them (cached), and the job names load when you open a branch. **By author** breaks the same numbers down per merge request author (from the merge request lookup, no extra calls): their passing merge requests, how many passed first time, how many needed retries, the failed tries before passing, and the average; sort by the most failed tries or the highest average, and click a person to see their merge requests with each try.
### Group by

The **Group by** dropdown turns the list into one summary row per group: latest status, the last 10 runs as dots (oldest to newest), how many passed, average duration and when it last ran. Groups whose latest run failed come first. Click a group to see its runs; each run still expands into its children. When a group's runs span several branches, it first shows one summary row per branch (collapsed); a group with a single branch opens straight to its runs. Grouping by Branch / tag has no second level.

Merge request pipelines run on `refs/merge-requests/<number>/merge` (or `/head`). The dashboard shows their source branch instead, with a `!<number>` chip linking to the merge request, and groups them with that branch's other pipelines. The source branch comes from one batched lookup per project, cached for 5 minutes; if the merge request can't be read, the pipeline shows `!<number>`. The branch filter still matches GitLab's raw ref, so a branch name finds only that branch's own pipelines.

| Group by | One group per |
|---|---|
| Workflow name | `workflow: name`; pipelines without a name are labelled by what started them and their branch, e.g. "schedule · master", "merge request · topic/x", "push · main" |
| Child pipeline | child or downstream pipeline name, across every parent; each run links back to its parent |
| Branch / tag | ref |
| Trigger source | push, schedule, merge request, API, … |
| Project | project (group view only) |

Groups are built from a **window**: the last 100 pipelines, or the last hour, 6 hours, 12 hours, 24 hours, 7 days or 30 days. The dashboard reads at most 1,000 pipelines per window (300 per project in a group view) and child pipelines for at most 200 parents; when a window holds more, a banner says which period the groups cover. Workflow groups in a single project can load older runs beyond the window ("Load older runs"), with fewer details per row. Grouped views refresh every 30 s.

Filters (status, branch/tag), the grouping, the window and the chosen scope are kept in the URL, so views can be bookmarked and shared. The list refreshes every 10 s while something is running and every 30 s otherwise, and pauses in background tabs.

## GitLab token

Create a **group access token** (or a token for a bot user) with:

- scope **`read_api`**
- role **Reporter** or higher (Guest can't read jobs in private projects)

It only sees the groups and projects it belongs to. Downstream pipelines in projects outside its reach show as "limited" rows with a link to GitLab. Tokens expire, so put the expiry date in your calendar. When GitLab rejects the token, the dashboard says so on screen and in its log.

## Configuration

All settings are environment variables. See [`deploy/env.example`](deploy/env.example) for the annotated list.

| Variable | Default | Purpose |
|---|---|---|
| `GITLAB_URL` | required | e.g. `https://gitlab.example.com` |
| `GITLAB_TOKEN` / `GITLAB_TOKEN_FILE` | required | token, or a file containing it (preferred) |
| `GITLAB_CA_FILE` | | PEM CA bundle for an internally signed GitLab certificate |
| `LISTEN_ADDR` | `:8080` | listen address |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | | serve HTTPS directly (no reverse proxy) |
| `LOGO_FILE` | | logo shown left of the group/project name |
| `DEFAULT_SCOPE` | | `group:<path>` or `project:<path>` shown when the URL has none |
| `GROUP_FANOUT_LIMIT` | `50` | projects read for the group view |
| `CACHE_TTL` | `10s` | how long GitLab answers are reused |
| `GITLAB_TIMEOUT` | `20s` | per-request timeout to GitLab |

## Build

Requirements: Go 1.24+ and Node 20+ **on the build machine only**.

```bash
make build                               # bin/gitlab-dashboard-<os>-<arch>
make build GOOS=linux GOARCH=amd64       # cross-compile for a Linux VM
make test                                # go vet, go test -race, TypeScript check
```

The binary is built with `CGO_ENABLED=0` and is fully static. `gitlab-dashboard version` prints the version and commit.

## Deploy on a VM (systemd)

```bash
make build GOOS=linux GOARCH=amd64
scp -r bin/gitlab-dashboard-linux-amd64 deploy vm:/tmp/
ssh -t vm 'sudo /tmp/deploy/systemd/install.sh /tmp/gitlab-dashboard-linux-amd64'   # asks for the token
ssh -t vm 'sudo vi /etc/gitlab-dashboard/env && sudo systemctl enable --now gitlab-dashboard'
```

- Runs as the unprivileged `gitlab-dashboard` user with systemd sandboxing, and `Restart=always`.
- Config is in `/etc/gitlab-dashboard/env` (mode 0600). Logs: `journalctl -u gitlab-dashboard -f`.
- The token is in `/etc/gitlab-dashboard/token` (root only, mode 0600), not in the env file. systemd hands it to the service as a credential (`LoadCredential=`, systemd 248 or newer: Debian 12, Ubuntu 22.04, RHEL 9 and later). To replace it: `sudo install -m 600 /dev/stdin /etc/gitlab-dashboard/token <<< 'glpat-…'` then `sudo systemctl restart gitlab-dashboard`.
- Without a reverse proxy, set `TLS_CERT_FILE`/`TLS_KEY_FILE` and `LISTEN_ADDR=:443`. The unit grants only the capability to bind low ports.
- Upgrades: run `install.sh` again with the new binary; it restarts the service.

### Quick setup (one env file)

For a quick long-running instance: one env file with everything, token included, and a minimal unit from `deploy/quick/`. On the VM, from a copy of the repo (or just `deploy/quick/` and the binary):

```bash
sudo install -m 755 bin/gitlab-dashboard-linux-amd64 /usr/local/bin/gitlab-dashboard
sudo install -m 600 deploy/quick/env.example /etc/gitlab-dashboard.env
sudo vi /etc/gitlab-dashboard.env          # set GITLAB_URL and GITLAB_TOKEN
sudo install -m 644 deploy/quick/gitlab-dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now gitlab-dashboard
```

- Logs: `journalctl -u gitlab-dashboard -f`. After editing the env file: `sudo systemctl restart gitlab-dashboard`.
- Upgrade: install the new binary the same way, then restart.
- The env file stays root-only (mode 0600); the service itself runs as a throwaway unprivileged user (`DynamicUser=yes`). It has none of the sandboxing above; use the full setup for anything longer-lived. Both units are named `gitlab-dashboard`, so use one or the other.

## Deploy with Docker + HAProxy

```bash
cd deploy/docker
cp ../env.example .env                     # set GITLAB_URL; leave GITLAB_TOKEN empty
mkdir -p secrets certs
printf '%s' 'glpat-…' > secrets/gitlab_token && chmod 600 secrets/gitlab_token
cat server.crt server.key > certs/site.pem
docker compose up -d --build
```

HAProxy terminates TLS, redirects HTTP to HTTPS, and health-checks `/healthz`. The app container is read-only, drops all capabilities and runs as non-root on a distroless base image.

## Local development

```bash
make dev-fake      # fake GitLab with demo data on :8929
make dev-server    # dashboard on :8080 using the fake
make dev-ui        # optional: Vite dev server with hot reload on :5173
```

`internal/fakegitlab` imitates the GitLab GraphQL/REST calls the dashboard makes. The Go tests use it too.

## GitLab APIs used

All calls are reads:

- GraphQL `project.pipelines` and `project.pipeline(iid).downstream` for pipeline lists, stages, upstream/downstream links
- REST `GET /projects/:id/pipelines/:id/bridges` to name children by trigger job and find unstarted/hidden ones
- REST `GET /projects/:id/pipelines/:id/jobs?scope[]=failed` (with bridges) for the failed jobs behind a failing stage, and to follow failed trigger jobs into the pipelines they started
- REST `GET /groups/:id/projects`, `GET /groups`, `GET /projects` for the group view and the scope picker
- REST `GET /groups/:id`, `GET /projects/:id` for the title, `GET /projects/:id/pipelines?name=` for older runs of a workflow, and `GET /projects/:id/merge_requests?iids[]=` for the source and target branch and author of merge request pipelines

## Roadmap

No further work is planned for now.

- **Alerts** (notifications via GitLab pipeline webhooks): dropped, to keep the dashboard stateless with no login or database.
- **Stage/job graph and live log tail:** on hold. If it's picked up again, the first decision is who may read job logs, since the dashboard has no login and logs in GitLab need Reporter access.

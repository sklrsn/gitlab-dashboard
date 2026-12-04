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

Below the tiles, four sections start **folded** for everyone: Where pipelines fail, Merge requests, Commit journey and Visitors (Beta). A folded section shows a one-line summary worked out from data the page already has; what's inside, and any GitLab calls it needs, loads only when you open it. Nothing about which sections are open is remembered: everyone gets the same view.

**Where pipelines fail** ranks the stages that failed in those failed pipelines, by stage or by pipeline and stage, with the pipelines each stage failed in. A failed pipeline counts once for each stage that failed; allowed failures don't count. The counts use the stage results GitLab returns with each pipeline, so they cost no extra GitLab calls.

Click a row to see the **failed jobs** in that stage, ranked by how many pipelines each failed in; click a job to see those runs with a link to the job log. Parallel jobs (`e2e 2/4`) and matrix jobs fold into one row that shows how many shards or variants failed, and trigger jobs are marked. A pipeline can fail in several jobs, so job counts can add up to more than the stage count. Allowed failures and retried attempts don't count. Jobs load when you open a row: two GitLab calls per failed pipeline, for the newest 20, cached (longer for pipelines that finished a while ago). The Pipelines toggle shows the failed pipelines instead. Open a failed **trigger job** to see **where its child pipelines failed**: the stages and jobs that failed in the pipelines it started, and on each run a line like "child #74700 failed in unit-test › pytest-unit" linking to the child and the job log. A child that only failed through its own trigger job is followed down to where a real job failed (up to 3 levels). This reads each child's failed jobs when you open the trigger job (two calls per child, cached, at most 60 per row); a child in a project the token can't read shows as a link only. The range only limits the counts and grouped views; the flat list still pages back with "Load more".


### Merge requests

The **Merge requests** section counts the merge requests that ran pipelines in the range, by **target branch**: how many there are, how many are passing, failing, or still running, and how many pipelines they ran. A merge request is failing when its latest pipeline in the range failed, so one fixed by a later push counts as passing. Branches with the most failing merge requests come first. Click a branch to list its merge requests, failing first, with their source branch, latest status and run count; for each failing one it says where the latest pipeline failed (stage › job, and for a trigger job, the stage and job in the child pipeline). With a branch filter set, the section shows merge requests from or into that branch (their pipelines run on `refs/merge-requests/...`, so an exact ref match would show none). The counts reuse the pipelines and merge request lookup the dashboard already reads; where they failed is read when you open a branch. A merge request the token can't read is listed under "unknown target".

**Failures before passing** shows how merge requests got to green. Of the merge requests passing now: how many passed on the first try, how many needed retries, how many failed tries those had before their latest passing pipeline, and the average. Below that, the stages that failed in those tries are ranked; a trigger stage (like `workflows`) counts as the stage that failed in the child pipeline it started. The branch table adds the average for each target branch, and each merge request lists its tries oldest first, e.g. `#741 unit-test › pytest-unit → #752 passed`. Only tries in the selected range count, so a merge request that started before the range shows just its later tries. The counts need no extra calls; following trigger stages into child pipelines reads them (cached), and the job names load when you open a branch. **By author** breaks the same numbers down per merge request author (from the merge request lookup, no extra calls): their passing merge requests, how many passed first time, how many needed retries, the failed tries before passing, and the average; sort by the most failed tries or the highest average, and click a person to see their merge requests with each try.

### Commit journey

**Commit journey** lists, per branch, the commits that landed in the range: one row per push pipeline on the branch (a merge, or a direct push; several commits pushed at once run one pipeline and show as one). Default branches come first, then the branches with the most landings; tag pipelines are left out (each project's 100 most recently updated tags are read, cached for 5 minutes). Open a branch to see where each landing came from: the merged merge requests are read (one call, cached) and matched by the commit they landed as (merge commit, squash commit, or the head when fast-forwarded); landings that match none are direct pushes. Merge requests merged in the range with no pipeline on the branch (e.g. `[skip ci]`) are listed too. Open a commit for its **trace**, top to bottom: the commit; the merge request it came from, with each try and where it failed, or "pushed directly"; the pipelines on the commit and, nested, every child and downstream pipeline they started (other projects included, up to 3 levels and 40 pipelines); and the tags containing the commit with their pipelines and what those started. A trace takes 5–15 GitLab calls, cached. Each merge or push also lists its **incoming commits**, every commit it brought onto the branch (read when you open it: two calls, cached, up to 100 commits), each tagged with where it came from: part of a merge request, cherry-picked, pushed directly, or the merge commit. Each opens its own journey; a commit that came in with others has no pipeline of its own, so the journey says which pipeline it ran in. **Cherry-picks** are linked both ways, by the `(cherry picked from commit …)` line that `git cherry-pick -x` and GitLab's Cherry-pick button add: a cherry-pick's journey names the original (its branch and merge request, and opens its journey), and the original's journey lists where it was cherry-picked to. Finding those reads the recent commits on up to 20 recently updated branches that don't contain the original (one call each, cached). Cherry-picks made without `-x` carry no reference and can't be linked.

### Visitors (Beta)

**Visitors** lists the addresses that used the dashboard in the range, heaviest first, so someone generating too much traffic can be limited at the reverse proxy. Per address: host name (reverse DNS, looked up in the background and cached for an hour), browser, tabs open and page loads in the last 5 minutes, and when it was last seen; your own address is marked **(you)**. An address is **heavy** with more than one tab open, or more than 10 page loads in 5 minutes. Each open tab sends a random ID made up when the page loads (kept nowhere) so tabs can be counted. Above the list: requests per minute, the busiest address's share, and GitLab calls per minute (most requests are served from the cache and never reach GitLab). Several people behind one shared address (office NAT, VPN) look like one visitor with several tabs.

The list is kept in memory and starts empty when the service restarts. It stays small: addresses unseen for 30 days are dropped, at most 1,000 are kept (the least recently seen makes room), and per address only the last 5 minutes of tabs and page loads are kept. Storage sits behind an interface, so it can be made persistent later. Behind a reverse proxy, set `TRUSTED_PROXIES` (and `option forwardfor` in HAProxy), or every visitor shows as the proxy's address.

**Abusers.** An address becomes an abuser when it stays heavy for 15 minutes or more, makes more than 30 page loads in 5 minutes, or makes more than 30 requests a minute for 15 minutes (a script without tabs). While it's abusive and for 24 hours after, a red banner at the top of the page names it, for everyone, with its host name; the Visitors section keeps each abuser's history (episodes, peak tabs, reloads and request rate, last seen, and whether it's in the block list, its block has expired, or it's whitelisted) for 90 days, at most 200 addresses. The banner says "will be blocked" when `BLOCKLIST_FILE` is set, "may be blocked" otherwise.

### Blocking abusers with HAProxy

With `BLOCKLIST_FILE` set, the dashboard keeps that file listing the addresses to block: one per line, after comment lines saying when each block runs out. It's rewritten only when the list changes and swapped in whole; after a restart the dashboard reads it back, so blocks keep their end times. Trusted proxies and addresses in `WHITELIST_FILE` (one IP or CIDR range per line, `#` comments, edits picked up without a restart) are never listed: without the first, a missing `TRUSTED_PROXIES` would get HAProxy itself, and so everyone, blocked.

Two services do the work, with HAProxy on the same VM:

```
gitlab-dashboard.service            producer: writes /etc/gitlab-dashboard/block.lst
gitlab-dashboard-blocklist.service  consumer: once a minute, copies it to /etc/haproxy/block.lst
                                    if it changed, and reloads HAProxy if it's running
haproxy.service                     reads /etc/haproxy/block.lst on start and reload
```

The dashboard depends on nothing. The consumer starts after it (`Requires=` and `After=`), and because the dashboard only reports "started" once `block.lst` is written (`Type=notify`), the file is always there when the consumer begins. A reload keeps open connections. The dashboard writes a new abuser to `block.lst` at once, so it's blocked in HAProxy within about a minute. `WHITELIST_SYNC_INTERVAL` in the env file (default `15s`, from 5s to 1h) sets how often the dashboard re-reads `whitelist.lst` and refreshes `block.lst` for whitelist edits and blocks that ran out; those reach HAProxy within that interval plus a minute. On the VM, from a copy of the repo (`deploy/quick/` holds all four files):

```bash
# Dashboard: settings, whitelist, unit
echo 'BLOCKLIST_FILE=/etc/gitlab-dashboard/block.lst' | sudo tee -a /etc/gitlab-dashboard/env
echo 'WHITELIST_FILE=/etc/gitlab-dashboard/whitelist.lst' | sudo tee -a /etc/gitlab-dashboard/env
sudo install -m 644 deploy/quick/whitelist.lst /etc/gitlab-dashboard/whitelist.lst
sudo install -m 644 deploy/quick/gitlab-dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl restart gitlab-dashboard

# HAProxy's copy: an empty one first, so HAProxy can always start, then the consumer
sudo install -m 644 deploy/quick/block.lst /etc/haproxy/block.lst
sudo install -m 644 deploy/quick/gitlab-dashboard-blocklist.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now gitlab-dashboard-blocklist
```

Then, in the HAProxy frontend for the dashboard (with `option forwardfor`, and the dashboard's `TRUSTED_PROXIES` set to HAProxy's address), and `sudo haproxy -c -f /etc/haproxy/haproxy.cfg && sudo systemctl reload haproxy`:

```
http-request deny deny_status 429 if { src -f /etc/haproxy/block.lst }
```

`whitelist.lst` is yours to edit; `block.lst` is written by the dashboard (don't edit it; remove an address by adding it to the whitelist). HAProxy reads its copy as root while loading its config, so root ownership and mode 644 are enough.

The quick unit runs as root so it can write in `/etc/gitlab-dashboard`. The full setup runs as the `gitlab-dashboard` user: `install.sh` makes the folder group-writable for it with the sticky bit (`1770`), so it can replace its own `block.lst` but can't delete or replace the root-owned env file, token or whitelist. On an existing full install, run `sudo chmod 1770 /etc/gitlab-dashboard` once, or reinstall the unit with `install.sh`. The same consumer service works with it. The Docker setup doesn't write the file: its containers are read-only.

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
| `TRUSTED_PROXIES` | | reverse proxies (IPs or CIDR ranges, comma-separated) whose `X-Forwarded-For` is believed, for Visitors |
| `BLOCKLIST_FILE` | | file kept up to date with the addresses to block, for HAProxy, e.g. `/etc/gitlab-dashboard/block.lst` |
| `WHITELIST_SYNC_INTERVAL` | `15s` | how often the whitelist is re-read and the block list refreshed for whitelist edits and expired blocks (new abusers are written at once) |
| `WHITELIST_FILE` | | file of addresses and CIDR ranges never to block, one per line, e.g. `/etc/gitlab-dashboard/whitelist.lst` |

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
sudo install -D -m 600 deploy/quick/env.example /etc/gitlab-dashboard/env
sudo vi /etc/gitlab-dashboard/env          # set GITLAB_URL and GITLAB_TOKEN
sudo install -m 644 deploy/quick/gitlab-dashboard.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now gitlab-dashboard
```

- Logs: `journalctl -u gitlab-dashboard -f`. After editing the env file: `sudo systemctl restart gitlab-dashboard`.
- Upgrade: install the new binary the same way, then restart.
- Moving from the older `/etc/gitlab-dashboard.env`: `sudo install -d -m 755 /etc/gitlab-dashboard && sudo mv /etc/gitlab-dashboard.env /etc/gitlab-dashboard/env`, then install the new unit, `sudo systemctl daemon-reload` and restart.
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
- REST `GET /projects/:id/repository/tags` (to leave tag pipelines out of Commit journey), `GET /projects/:id/merge_requests?state=merged&target_branch=` (where landings came from), for incoming commits `GET /projects/:id/pipelines/:id` (the push's before commit) and `GET /projects/:id/repository/commits?ref_name=before..after`, for cherry-picks `…/commits/:sha/refs?type=branch`, `GET /projects/:id/repository/branches` and `…/repository/commits?ref_name=<branch>&since=`, and for a commit trace `GET /projects/:id/repository/commits/:sha`, `…/commits/:sha/merge_requests`, `…/commits/:sha/refs?type=tag`, `GET /projects/:id/merge_requests/:iid/pipelines` and `GET /projects/:id/pipelines?sha=` / `?ref=`

## Roadmap

No further work is planned for now.

- **Alerts** (notifications via GitLab pipeline webhooks): dropped, to keep the dashboard stateless with no login or database.
- **Stage/job graph and live log tail:** on hold. If it's picked up again, the first decision is who may read job logs, since the dashboard has no login and logs in GitLab need Reporter access.

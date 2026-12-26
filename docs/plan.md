# Drydock plan and status

Goal: a DevOps engineer works in chat. Drydock writes the scripts, playbooks and config, shows them, runs them after approval, and reads the result. Paste a link to a project and it also builds, tests, releases and watches it. A person approves every change.

Status words mean the following. **Real** was run on a real AWS EC2 server. **Lab** was run against a local SSH server with real Docker, or a local AWS simulator. **Not run** is written and covered by unit tests at most.

## Phase 1: chat that says what it needs. Done

- One "Your turn" card always shows the next thing Drydock needs, or that nothing is needed. The model reads the same facts, so they cannot disagree. (Real)
- One card per step, with commands and output one click away. Repeated attempts are merged. (Real)
- Missing settings are found in the source and asked for in one private form. (Real)
- When a model fails, chat shows the reason. (Real)

## Phase 2: any source. Done

- GitHub, GitLab, Bitbucket and any Git server over HTTPS or SSH, a branch, tag, commit or subfolder. (Lab. GitHub: Real)
- A ZIP or a folder on this computer. (Lab)
- Private repositories through the Git sign-in on this computer. (Lab over SSH.) A GitHub token. (Not run)

## Phase 3: any app on any Linux server. Done

- Docker is the only requirement, and Drydock installs it on Ubuntu after approval. No runner has to be registered. (Real)
- Web apps, APIs, static sites, workers, one-time jobs and downloadable builds. (Lab. Django: Real)
- Built-in recipes: Node.js, Python, Go, static and a repository's own Dockerfile (Lab). Java, .NET, Ruby, PHP, Rust, Elixir and Deno (Not run).
- PostgreSQL and Redis next to the app (Lab). MySQL and MongoDB (Not run).
- Rehearsal in a temporary copy, backup, migration, health check. (Real) Automatic restore after a bad release. (Lab)
- Your own domain with HTTPS. (Not run)

## Phase 4: environments. Done

- Staging, production and others side by side, each with its own release, values, database and address. (Lab)
- Promote the exact tested image on the same server (Lab), or rebuild the commit on another server (Not run).
- Builds and rehearsals can run without asking. Production always asks. (Lab)

## Phase 5: running the app. Done

- Health, logs, memory, restarts and uptime in chat. (Real)
- Roll back, with a confirmation. (Real) Restart, stop, start and remove. (Lab)
- Checks every minute from the server itself, with messages to Slack, Discord, Teams, ntfy or a webhook, and an optional restart after three failures. (Checks: Real. Messages: Lab, to a test webhook)

## Phase 6: AWS without a server. Done, needs a real account

- Lambda functions, web apps on Lambda, and any CloudFormation or SAM template. (Lab)
- Signs in through the AWS CLI. Drydock never sees a key. The exact IAM policy it needs is generated for each project.
- Every release shows AWS's own list of changes and warns about wide permissions and public access. (Lab)
- Update, no-change detection, roll back and delete. (Lab)

## Phase 7: scripts in chat. Done, needs a real model

- Ask for anything on a server. The model answers with a script and its files, such as a Compose file or a playbook. Nothing runs until a person approves those exact bytes for that exact machine. (Lab, with canned model answers. Not run with a real model)
- Live output, Stop, and a way to pick up the result after a lost connection. (Lab)
- The model reads the output and suggests the next step or a corrected script. (Lab: a Compose stack with nginx, PostgreSQL and Redis that failed once, and an Ansible playbook in check mode, then applied)
- Type `$` and a command, or paste a script, to run your own. (Lab)
- Drydock itself marks lines that delete data, change the firewall or sign-in, or run code from the internet. Checks that only read can run without asking, if you allow it. (Lab)
- Every script that ran is kept as files in the project. (Lab)

## Phase 8: one look. Done

- Three signal colors from the logo: blue for go and healthy, gold for your turn, red for stopped or failed. Flat color, light and dark. (Desktop app on Linux. Not seen on a Mac)
- A Status page with health checks, outages, every container, the release, the server and the app log. (Lab)

## Phase 9: next

1. Run phase 6 in a real AWS account, starting with a function that has no secrets.
2. Run the recipes, databases and HTTPS marked "Not run" on a real server.
3. Azure and Google Cloud. Today Drydock can check an Azure sign-in and deploy to a virtual machine over SSH. It cannot deploy to their serverless services.
4. Try OpenTofu, Kubernetes and Helm through scripts on real targets.
5. Signed Mac and Windows installers. These need a build on that system and signing certificates. Drydock builds in Linux containers.
6. Several servers behind one load balancer. Each release goes to one server today, and the app is unavailable for a few seconds while versions switch.

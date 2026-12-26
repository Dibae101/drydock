# Deploying with Drydock

Everything happens in chat. The **Your turn** card tells you what is needed next.

## Ask for anything

Connect a server, then say what you need: "Set up nginx with HTTPS in front of my app", "Why is the disk full?", "Write an Ansible playbook that hardens SSH". Drydock's model writes a script and the files it needs. You see all of it, where it runs, and any line that deletes data or can lock you out. Then you choose **Run it**, **Edit** or **Not now**.

- Output appears as it runs. **Stop** ends the script and everything it started.
- When it finishes, the model reads the output and suggests the next step or a fix. Each change waits for you.
- Type `$ df -h` to run your own command, or paste a script in a code block.
- Allow **checks that only read** to run without asking if you want a faster conversation. Drydock decides what counts, not the model. It accepts only simple commands it knows.
- Scripts share one working folder on the server, `~/.drydock/work/<project>`, so OpenTofu state and earlier files are still there. Each script that ran is also saved under **Files**, in `scripts/`.
- Scripts never contain secret values. Drydock refuses one that does.

## To a server

1. **Paste a link to your code**, for example `https://github.com/you/app`. A Git SSH address or a folder path works too.
2. **Connect a server.** Paste its address and your key's path: `ubuntu@203.0.113.10 ~/Downloads/server.pem`. Drydock shows the server's fingerprint. Compare it with the one in your provider's console before you confirm.
3. **Approve the steps.** Drydock installs Docker if it is missing, builds the app, and asks for any settings the code needs.
4. **Release.** Drydock tries a temporary copy first. If the new version fails its check, the old one comes back.

Your app is private to the server at first. In the desktop app, **Open app** shows it through your SSH connection. To make it public, open **Settings → Where it is served** and enter a domain, or allow anyone. Your firewall or security group must allow the port, or ports 80 and 443 for a domain.

## To AWS without a server

1. Set up a profile once: `aws configure sso`. Use a role made for deployment, not an administrator.
2. On the **Where should it run?** card choose **AWS Lambda or CloudFormation**, then the profile and region.
3. Approve the package, then read the list of changes AWS returns before you release.

Drydock uses `template.yaml` from your repository if there is one. Otherwise it creates one Lambda function with its own role, log and URL. If your role is missing a permission, Drydock names it. The full policy is in **Files**, under `aws/deployer-policy.json`.

## Secret values

Enter them only in the private form. They stay in memory on your computer. On a server they are kept in `~/.drydock/apps/<app>/env`, readable only by that account. On AWS they go to Secrets Manager. They are never written to the project, the chat or a model request.

## Looking after the app

| Say | You get |
| --- | --- |
| is my app healthy? | State, health check, memory and recent log. The **Status** page shows the same with history, outages, containers and the server |
| set up alerts | A check every minute from the server, with messages if you want them |
| roll back | A confirmation, then the previous version |
| open secret values | The private form |

**Promote** sends the live version to another environment. Rolling back the app does not undo database changes. Before every release the server backs up PostgreSQL and the app's data folders and keeps the last five copies in `~/.drydock/apps/<app>/backups`. If that backup fails, nothing is released. MySQL and MongoDB are not backed up, so make your own copy first.

## If something fails

Chat shows the last lines of the log and the likely cause. **Ask Drydock to fix it** sends that log to your model and shows its suggested change for you to accept. You can deploy without a model, but you won't get explanations or fixes.

## Limits

- Any Linux server with Docker works. Automatic Docker installation needs Ubuntu 22.04 or newer and `sudo` without a password.
- Lambda packages can be up to 250 MB unpacked. Apps that keep data in local files need a server.
- See [the plan](plan.md) for what has and has not been run for real.

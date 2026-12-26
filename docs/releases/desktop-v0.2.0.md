## Ask for the work in chat, and approve the script that does it

Say what you need in your own words. Drydock writes the shell script, playbook, Compose file or config, shows you the exact text and where it will run, and starts it only after you approve. Its output comes back into the chat, and the model uses it to answer you or to propose the next step.

**Scripts in chat**
- Approval covers the exact text and the exact machine. If either changes, Drydock asks again.
- Watch the output live, stop a script, or pick it up again after a lost connection.
- Type `$` and a command to run your own. Drydock warns you about lines that delete data, restart the machine or change who can sign in.
- You can allow simple checks, such as disk use and service status, to run without asking. Anything that changes the machine still waits for you.
- Each script is kept in the project's files.

**Deploy from code**
- Bring a Git repository, folder or ZIP. Drydock works out how to build and start it, asks only for the values it needs, tests the image and then releases it.
- Keep development, staging and production separate. Production always needs its own approval.
- Roll back, back up PostgreSQL and the app's stored files, and get alerts through a webhook.
- Deploy to an AWS account with Lambda or CloudFormation.

**A new interface**
- A redesigned desktop app in the colors of the logo, in light and dark. Blue means go, gold means it is your turn, red means something stopped.
- The Status page shows the app, its parts, the server, recent incidents and logs together.
- The file list scrolls again.

**Before you rely on it**

This is a preview. Do not use it for production systems yet.
- It was tested end to end on Linux test servers with a scripted stand-in for the model. This version has not been used with a live model, a live AWS account or a public domain with HTTPS.
- Each environment runs on one server, and a release stops the app for a few seconds.
- MySQL and MongoDB data is not backed up by Drydock.
- On Windows, Drydock deploys to servers and AWS. It does not run apps or scripts on the Windows computer itself.

Packages are unsigned and unnotarized. Verify your download against SHA256SUMS.txt and install manually.

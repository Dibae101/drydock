import jenkins.model.Jenkins
import hudson.model.FreeStyleProject
import hudson.security.HudsonPrivateSecurityRealm
import hudson.security.FullControlOnceLoggedInAuthorizationStrategy
import hudson.tasks.Shell

def instance = Jenkins.get()
instance.setSlaveAgentPort(-1)
def realm = new HudsonPrivateSecurityRealm(false)
realm.createAccount("operator", UUID.randomUUID().toString())
instance.setSecurityRealm(realm)
def strategy = new FullControlOnceLoggedInAuthorizationStrategy()
strategy.setAllowAnonymousRead(false)
instance.setAuthorizationStrategy(strategy)
instance.setNumExecutors(1)
instance.save()
def job = instance.getItem("warehouse") ?: instance.createProject(FreeStyleProject.class, "warehouse")
job.getBuildersList().clear()
job.getBuildersList().add(new Shell('''#!/bin/sh
set -eu
cp -R /src/. .
export PATH=/usr/share/dotnet:$PATH
dotnet --version
dotnet build Warehouse.slnx --configuration Release
dotnet run --project Warehouse.Specs --configuration Release --no-build
dotnet publish Warehouse.Api --configuration Release --no-build --output /out
'''))
job.save()
job.scheduleBuild2(1)

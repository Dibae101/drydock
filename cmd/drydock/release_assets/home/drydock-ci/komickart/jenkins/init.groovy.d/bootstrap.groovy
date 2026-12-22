import jenkins.model.Jenkins
import hudson.model.FreeStyleProject
import hudson.security.HudsonPrivateSecurityRealm
import hudson.security.FullControlOnceLoggedInAuthorizationStrategy
import hudson.tasks.Shell
def j = Jenkins.get()
def passFile = new File('/home/drydock-ci/komickart/jenkins-admin')
if (!(j.securityRealm instanceof HudsonPrivateSecurityRealm)) {
  def realm = new HudsonPrivateSecurityRealm(false)
  realm.createAccount('drydock-admin', passFile.text.trim())
  j.setSecurityRealm(realm)
}
def auth = new FullControlOnceLoggedInAuthorizationStrategy()
auth.setAllowAnonymousRead(false)
j.setAuthorizationStrategy(auth)
j.setSlaveAgentPort(-1)
j.setNumExecutors(1)
def job = j.getItem('komickart')
if (job == null) {
  job = j.createProject(FreeStyleProject, 'komickart')
  job.setDescription('KomicKart pinned public revision: Docker build, Django validation, Compose rollout and HTTP smoke tests.')
  job.getBuildersList().add(new Shell('/opt/drydock-komickart/release.sh'))
  job.save()
}
j.save()

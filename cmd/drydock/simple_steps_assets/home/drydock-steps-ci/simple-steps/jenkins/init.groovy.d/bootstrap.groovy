import jenkins.model.Jenkins
import hudson.model.FreeStyleProject
import hudson.security.HudsonPrivateSecurityRealm
import hudson.security.FullControlOnceLoggedInAuthorizationStrategy
import hudson.tasks.Shell
def j = Jenkins.get()
def passFile = new File('/home/drydock-steps-ci/simple-steps/jenkins-admin')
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
def job = j.getItem('simple-steps')
if (job == null) {
  job = j.createProject(FreeStyleProject, 'simple-steps')
  job.setDescription('Simple Steps pinned public revision: Docker build, Django validation, Compose rollout and HTTP smoke tests.')
  job.getBuildersList().add(new Shell('/opt/drydock-simple-steps/release.sh'))
  job.save()
}
j.save()

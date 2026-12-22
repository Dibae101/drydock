set -euo pipefail
test "$(id -un)" = ubuntu
. /etc/os-release
test "$ID" = ubuntu && test "$(dpkg --print-architecture)" = amd64
sudo -n true
root=/opt/drydock-simple-steps
ci=/home/drydock-steps-ci/simple-steps
temp=$(mktemp -d); trap 'rm -rf "$temp"' EXIT
base64 -d > "$temp/recipes.tar"
rev=$(sha256sum "$temp/recipes.tar" | cut -d" " -f1)
if [ -x "$root/chat-release" ] && [ -f "$root/.ready" ] && [ "$(cat "$root/.ready")" = "$rev" ] && systemctl is-active --quiet drydock-simple-steps-jenkins.service; then
  echo 'Verified existing Simple Steps release tooling.'
  exit 0
fi
printf '%s\n' 'Preparing the registered Simple Steps test VM. No public ports will be opened.'
mkdir "$temp/recipes"
tar --no-same-owner --no-same-permissions -xf "$temp/recipes.tar" -C "$temp/recipes"

packages=(docker.io docker-compose-v2 uidmap rootlesskit slirp4netns fuse-overlayfs dbus-user-session openjdk-21-jre-headless unzip)
installed=$( (dpkg-query -W -f='${db:Status-Status}\n' "${packages[@]}" 2>/dev/null || true) | awk '$0=="installed"{n++} END{print n+0}' )
if [ "$installed" != "${#packages[@]}" ]; then
  echo 'Installing Docker, Compose and Java prerequisites.'
  sudo -n apt-get update -qq > "$temp/apt.log" 2>&1 || { tail -12 "$temp/apt.log"; exit 1; }
  sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq docker.io docker-compose-v2 uidmap rootlesskit slirp4netns fuse-overlayfs dbus-user-session openjdk-21-jre-headless unzip > "$temp/apt.log" 2>&1 || { tail -12 "$temp/apt.log"; exit 1; }
fi
if ! id drydock-steps-ci >/dev/null 2>&1; then
 sudo -n adduser --disabled-password --gecos '' drydock-steps-ci
fi
uid=$(id -u drydock-steps-ci)
test "$(getent passwd drydock-steps-ci | cut -d: -f6)" = /home/drydock-steps-ci
sudo -n loginctl enable-linger drydock-steps-ci
sudo -n systemctl start "user@$uid.service"
as_ci=(sudo -n -H -u drydock-steps-ci)
sock="unix:///run/user/$uid/docker.sock"
if ! "${as_ci[@]}" env DOCKER_HOST="$sock" docker info --format '{{json .SecurityOptions}}' 2>/dev/null | grep -q 'name=rootless'; then
 "${as_ci[@]}" env XDG_RUNTIME_DIR="/run/user/$uid" PATH='/usr/share/docker.io/contrib:/usr/bin:/bin' /usr/share/docker.io/contrib/dockerd-rootless-setuptool.sh install --force > "$temp/rootless.log" 2>&1 || :
fi
"${as_ci[@]}" env XDG_RUNTIME_DIR="/run/user/$uid" systemctl --user enable --now docker.service
"${as_ci[@]}" env DOCKER_HOST="$sock" docker info --format '{{json .SecurityOptions}}' | grep -q 'name=rootless'
echo 'Rootless Docker and Compose verified.'
sudo -n install -d -m 0755 "$root" "$root/bin" "$root/terraform"
"${as_ci[@]}" install -d -m 0700 "$ci" "$ci/terraform" "$ci/jenkins/init.groovy.d"
assets="$temp/recipes/opt/drydock-simple-steps"
for f in release.sh chat-release terraform/main.tf; do sed -i "s|/run/user/1001/|/run/user/$uid/|g" "$assets/$f"; done
for f in .dockerignore Dockerfile compose.yaml smoke.py nginx.conf terraform/main.tf; do sudo -n install -m 0644 "$assets/$f" "$root/$f"; done
for f in release.sh chat-release; do sudo -n install -m 0755 "$assets/$f" "$root/$f"; done
sed -i "s/user@1001.service/user@$uid.service/g" "$temp/recipes/etc/systemd/system/drydock-simple-steps-jenkins.service"
sudo -n install -m 0644 "$temp/recipes/etc/systemd/system/drydock-simple-steps-jenkins.service" /etc/systemd/system/drydock-simple-steps-jenkins.service
sudo -n install -o drydock-steps-ci -g drydock-steps-ci -m 0600 "$temp/recipes/home/drydock-steps-ci/simple-steps/jenkins/init.groovy.d/bootstrap.groovy" "$ci/jenkins/init.groovy.d/bootstrap.groovy"
"${as_ci[@]}" bash -se <<'SECRETS'
umask 077
cd /home/drydock-steps-ci/simple-steps
if [ ! -s jenkins-admin ]; then openssl rand -hex 32 > jenkins-admin; fi
printf 'machine 127.0.0.1 login drydock-admin password %s\n' "$(cat jenkins-admin)" > jenkins.netrc
SECRETS
dl=(curl -fsSL --max-time 75 --retry 2)
cd "$temp"
if [ ! -x "$root/bin/terraform" ]; then
 echo 'Downloading the pinned Terraform release.'
 v=1.17.3
 "${dl[@]}" "https://releases.hashicorp.com/terraform/$v/terraform_${v}_linux_amd64.zip" -O
 "${dl[@]}" "https://releases.hashicorp.com/terraform/$v/terraform_${v}_SHA256SUMS" -O
 grep " terraform_${v}_linux_amd64.zip$" "terraform_${v}_SHA256SUMS" | sha256sum -c
 unzip -q "terraform_${v}_linux_amd64.zip" terraform
 sudo -n install -m 0755 terraform "$root/bin/terraform"
fi
if [ ! -s "$root/jenkins.war" ]; then
 echo 'Downloading the pinned Jenkins release.'
 "${dl[@]}" https://get.jenkins.io/war-stable/2.580.3/jenkins.war -o jenkins.war
 echo '39f69dbd41d78b050183684f81e2eb581bf032ed1c529e5d8fa8884b5fd062e2  jenkins.war' | sha256sum -c
 sudo -n install -m 0644 jenkins.war "$root/jenkins.war"
fi
sudo -n systemctl daemon-reload
sudo -n systemctl enable --now --no-block drydock-simple-steps-jenkins.service
echo 'Planning the isolated Simple Steps network and persistent workspace.'
"${as_ci[@]}" bash -se <<'TF'
cd /home/drydock-steps-ci/simple-steps/terraform
cp /opt/drydock-simple-steps/terraform/main.tf .
t=/opt/drydock-simple-steps/bin/terraform
"$t" init -input=false -no-color > init.log 2>&1 || { tail -15 init.log; exit 1; }
"$t" plan -input=false -no-color -out=apply.plan > plan.log 2>&1 || { tail -15 plan.log; exit 1; }
"$t" show -json apply.plan | python3 -c 'import json,sys; changes={i["address"]:i["change"]["actions"] for i in json.load(sys.stdin).get("resource_changes",[])}; assert set(changes)=={"docker_network.app","docker_network.edge","docker_volume.workspace"} and all(a in (["create"],["no-op"]) for a in changes.values()),changes'
"$t" apply -input=false -no-color apply.plan
TF
"${as_ci[@]}" bash -se <<'JENKINS'
cd /home/drydock-steps-ci/simple-steps
u=http://127.0.0.1:18084/job/simple-steps/api/json
for n in $(seq 1 30); do
 if curl -fsS --max-time 4 --netrc-file jenkins.netrc "$u" >/dev/null 2>&1; then
  test "$(curl -sS --max-time 4 -o /dev/null -w '%{http_code}' "$u")" = 403
  exit 0
 fi
 sleep 2
done
echo 'Jenkins did not become ready. Check the server service before retrying.'
exit 1
JENKINS
printf "%s\n" "$rev" | sudo -n tee "$root/.ready" >/dev/null
echo 'Terraform resources and the private Jenkins job are ready.'

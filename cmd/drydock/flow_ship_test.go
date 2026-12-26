package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func shipTexts(files map[string]string) (map[string]string, []flowFile) {
	list := []flowFile{}
	for name, text := range files {
		list = append(list, flowFile{Path: name, Hash: digestString(text), Size: len(text)})
	}
	return files, list
}

func TestShipRecipesCoverCommonStacks(t *testing.T) {
	for _, tt := range []struct {
		name, build, kind string
		port              int
		files             map[string]string
		want              []string
	}{
		{"node api", "node", "service", 4100, map[string]string{"package.json": `{"name":"a","scripts":{"start":"node server.js"},"dependencies":{"express":"4"}}`, "server.js": "app.listen(process.env.PORT || 4100)"}, []string{"FROM node:", `CMD ["npm","start"]`, "USER node"}},
		{"python api", "python", "service", 8000, map[string]string{"requirements.txt": "fastapi\nuvicorn\n", "main.py": "from fastapi import FastAPI\napp = FastAPI()\n"}, []string{"FROM python:", "uvicorn", "USER app"}},
		{"go", "go", "service", 9090, map[string]string{"go.mod": "module x\ngo 1.24\n", "main.go": "package main\nimport \"net/http\"\nfunc main(){http.ListenAndServe(\":9090\",nil)}"}, []string{"FROM golang:", "USER nobody"}},
		{"java", "maven", "service", 8080, map[string]string{"pom.xml": "<project><properties><java.version>21</java.version></properties><dependency><artifactId>spring-boot-starter-web</artifactId></dependency></project>", "src/main/java/A.java": "class A{}"}, []string{"FROM", "app.jar"}},
		{"static", "static", "static", 8080, map[string]string{"index.html": "<h1>hi</h1>"}, []string{"FROM"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			texts, files := shipTexts(tt.files)
			r, err := deriveRecipe(texts, files, flowConfig{Build: tt.build, Driver: shipDriver})
			if err != nil {
				t.Fatal(err)
			}
			if r.Kind != tt.kind || r.Port != tt.port || r.Origin != "generated" {
				t.Fatalf("got %s on %d from %s", r.Kind, r.Port, r.Origin)
			}
			for _, w := range tt.want {
				if !strings.Contains(r.Dockerfile, w) {
					t.Errorf("missing %q in\n%s", w, r.Dockerfile)
				}
			}
			if err := validDockerfile(r.Dockerfile); err != nil {
				t.Error(err)
			}
		})
	}
	texts, files := shipTexts(map[string]string{"Dockerfile": "FROM scratch\nEXPOSE 7000\n", "main.c": "int main(){}"})
	r, err := deriveRecipe(texts, files, flowConfig{Driver: shipDriver})
	if err != nil || r.Origin != "repository" || r.Dockerfile != "" || r.Port != 7000 {
		t.Fatalf("a repository Dockerfile must win: %+v %v", r, err)
	}
}

func TestNeedsListOnlyRequiredSettings(t *testing.T) {
	needs := detectNeeds(map[string]string{
		"settings.py": "from decouple import config\nSECRET_KEY = config('SECRET_KEY')\nPORT = config('EMAIL_PORT', cast=int)\nTLS = config('TLS', cast=bool)\nDEBUG = config('DEBUG', default=False, cast=bool)\n",
		"app.py":      "import os\nKEY = os.environ[\"PARTNER_KEY\"]\nOTHER = os.environ.get('OPTIONAL')\nos.environ['WRITTEN'] = '1'\n",
	}, ".")
	got := []string{}
	for _, n := range needs {
		got = append(got, n.Name+":"+n.Type)
	}
	if want := []string{"EMAIL_PORT:number", "PARTNER_KEY:text", "SECRET_KEY:text", "TLS:yes or no"}; !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	d := flowData{Recipe: &flowRecipe{Needs: needs}, SecretNames: []string{"SECRET_KEY"}, Skipped: []string{"TLS"}, Config: flowConfig{Env: map[string]string{"EMAIL_PORT": "25"}}}
	if open := d.openNeeds(); len(open) != 1 || open[0].Name != "PARTNER_KEY" {
		t.Fatalf("open: %v", open)
	}
}

func TestStandingApprovalNeverCoversInstallOrProduction(t *testing.T) {
	p := &flowProject{flowData: flowData{Autopilot: "release", Config: flowConfig{Driver: shipDriver, Environment: "staging"}}}
	for step, want := range map[string]bool{"build": true, "rehearsal": true, "release": true, "host": false} {
		if p.approves(step) != want {
			t.Errorf("%s: %v", step, !want)
		}
	}
	for _, env := range []string{"production", "prod", "live", "production-eu"} {
		if p.Config.Environment = env; p.approves("release") {
			t.Errorf("%s release ran without a person", env)
		}
	}
	p.Autopilot, p.Config.Environment = "rehearse", "staging"
	if p.approves("release") {
		t.Error("release needs its own choice")
	}
}

// Every remote script runs under the plain shell of an unknown server.
func TestShipScriptsParse(t *testing.T) {
	scripts := map[string]string{"prelude": shipPrelude, "status": serviceStatusScript}
	for name, s := range serviceScripts {
		scripts[name] = shipPrelude + s
	}
	for name, s := range scripts {
		cmd := exec.Command("/bin/sh", "-n")
		cmd.Stdin = strings.NewReader(s)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %s", name, out)
		}
	}
}

func TestSourcesAndUnsafeAddresses(t *testing.T) {
	for raw, want := range map[string]string{"https://github.com/a/b": "", "https://github.com/a/b/tree/dev/web": "dev", "git@example.com:team/app.git": "", "ssh://git@example.com/team/app.git": "", "/srv/app": ""} {
		ref, err := parseFlowSource(raw)
		if err != nil || ref.Ref != want {
			t.Errorf("%s: %+v %v", raw, ref, err)
		}
	}
	for _, raw := range []string{"https://user:pw@github.com/a/b", "http://github.com/a/b", "file:///etc", "ext::sh -c id", "-oProxyCommand=id", "git@host:../../x", "https://github.com/a/b\nx"} {
		if ref, err := parseFlowSource(raw); err == nil {
			t.Errorf("accepted %q as %+v", raw, ref)
		}
	}
}

func shipProject(t *testing.T) (*flowServer, *flowProject) {
	t.Helper()
	s, p := workflowFixture(t, nil)
	source := flowRequest(workflowZIP(t, map[string]string{"package.json": `{"name":"shop","scripts":{"start":"node server.js"},"dependencies":{"express":"4"}}`, "server.js": "app.listen(process.env.PORT || 3000)"}))
	source.Header.Set("Content-Type", "application/zip")
	source.URL.Path = "/api/workflow/upload"
	source.URL.RawQuery = "id=" + p.ID + "&kind=source&name=shop.zip&share=1&version=0"
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, source)
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if err := p.selectCheckedTarget(&targetCheck{Target: "server", SSHScope: strings.Repeat("a", 64), SSHAuth: "key", Reachable: true, OS: "Linux", CPU: 2, CheckedAt: time.Now()}, p.Version); err != nil {
		t.Fatal(err)
	}
	return s, p
}

func TestAnyServerNeedsNoRegistration(t *testing.T) {
	_, p := shipProject(t)
	if !p.Config.ships() || p.Recipe == nil {
		t.Fatalf("driver %q recipe %v", p.Config.Driver, p.RecipeError)
	}
	ids := []string{}
	for _, s := range p.Steps {
		ids = append(ids, s.ID)
	}
	if want := []string{"infra", "github", "host", "build", "rehearsal", "release"}; !slices.Equal(ids, want) {
		t.Fatalf("steps %v", ids)
	}
	if ask := p.yourTurn(); ask == nil || ask.Kind != "start" {
		t.Fatalf("ask %+v", ask)
	}
}

func TestEachEnvironmentKeepsItsOwnReleaseAndValues(t *testing.T) {
	_, p := shipProject(t)
	target := flowProfileName(p.Target)
	release := func(env, image string) {
		p.Release = &flowRelease{Kind: "service", Image: "sha256:" + strings.Repeat(image, 64), Run: p.Run, Revision: p.Revision, Environment: env, Target: target, At: time.Now()}
		p.SecretNames = []string{"KEY_" + strings.ToUpper(env)}
		if err := p.save(); err != nil {
			t.Fatal(err)
		}
	}
	release("staging", "a")
	if err := p.useEnvironment(flowInput{Version: p.Version, Kind: "production"}); err != nil {
		t.Fatal(err)
	}
	if p.Release != nil || len(p.SecretNames) != 0 || p.Status != "planning" {
		t.Fatalf("production started with staging's state: %+v %v", p.Release, p.SecretNames)
	}
	release("production", "b")
	if err := p.useEnvironment(flowInput{Version: p.Version, Kind: "staging", Profile: target}); err != nil {
		t.Fatal(err)
	}
	if p.Release == nil || p.Release.Environment != "staging" || !slices.Equal(p.SecretNames, []string{"KEY_STAGING"}) || p.Status != "complete" || len(p.Places) != 2 {
		t.Fatalf("%+v %v %s", p.Release, p.SecretNames, p.Status)
	}
	p.Release = nil
	if err := p.save(); err != nil || len(p.Places) != 1 || p.Places[0].Environment != "production" {
		t.Fatalf("removal kept %v %v", p.Places, err)
	}
}

func TestSecretsStayOutOfTheProject(t *testing.T) {
	s, p := shipProject(t)
	value := "correct-horse-battery"
	body := prettyFlow(map[string]any{"Action": "save", "ID": p.ID, "Environment": p.Config.Environment, "Names": []string{"API_KEY"}, "Values": map[string]string{"API_KEY": value}})
	r := flowRequest(body)
	r.URL.Path = "/api/workflow/secrets"
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("saved without the private form: %d", w.Code)
	}
	r = flowRequest(body)
	r.URL.Path = "/api/workflow/secrets"
	r.Header.Set("X-Drydock-Credential-Card", "1")
	w = httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), value) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if s.secrets.values(p.ID, p.Config.Environment)["API_KEY"] != value {
		t.Fatal("value was not kept in memory")
	}
	_ = filepath.WalkDir(p.dir, func(name string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if b, _ := os.ReadFile(name); strings.Contains(string(b), value) {
				t.Errorf("value written to %s", name)
			}
		}
		return nil
	})
}

func TestServersAreRememberedByIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	a := sshProfile{Host: "203.0.113.5", User: "ubuntu", Port: 22, Trust: "/tmp/known", Key: "/tmp/key"}
	b := a
	b.Host = "203.0.113.6"
	for _, p := range []sshProfile{a, b} {
		if err := rememberSSHServer("server", p); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(listSSHServers()); n != 2 {
		t.Fatalf("listed %d", n)
	}
	got, ok, err := boundSSHProfile("server", a.scope("server"), "key")
	if err != nil || !ok || got.Host != a.Host {
		t.Fatalf("%+v %v %v", got, ok, err)
	}
	if got, ok, _ := boundSSHProfile("server", a.scope("server"), "agent"); ok && terminalProfileMatches(got, "server", a.scope("server"), "agent") {
		t.Fatal("a key profile matched agent sign-in")
	}
	if got, ok, _ := boundSSHProfile("aws", a.scope("server"), "key"); ok {
		t.Fatalf("matched another platform: %+v", got)
	}
}

func TestKeyPathProblemsAreExplained(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "my key.pem")
	if err := os.WriteFile(key, []byte("k"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := localKeyPath(key); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Fatalf("open key: %v", err)
	}
	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	for _, typed := range []string{key, `"` + key + `"`, strings.ReplaceAll(key, " ", `\ `)} {
		if got, err := localKeyPath(typed); err != nil || got != key {
			t.Errorf("%s: %q %v", typed, got, err)
		}
	}
	for _, typed := range []string{"key.pem", filepath.Join(dir, "missing"), dir, "-----BEGIN OPENSSH PRIVATE KEY-----"} {
		if _, err := localKeyPath(typed); err == nil {
			t.Errorf("accepted %q", typed)
		}
	}
}

// ---- AWS ----

func TestCloudRecipes(t *testing.T) {
	for _, tt := range []struct {
		name, build string
		files       map[string]string
		check       func(flowRecipe, error) bool
	}{
		{"python handler", "python", map[string]string{"lambda_function.py": "def lambda_handler(event, context):\n    return 1\n"}, func(r flowRecipe, e error) bool {
			return e == nil && r.Kind == "function" && r.Cloud.Handler == "lambda_function.lambda_handler"
		}},
		{"node handler", "node", map[string]string{"package.json": "{}", "src/index.mjs": "export const handler = async () => ({})\n"}, func(r flowRecipe, e error) bool { return e == nil && r.Cloud.Handler == "src/index.handler" }},
		{"tests are not handlers", "node", map[string]string{"package.json": `{"scripts":{"start":"node server.js"},"dependencies":{"express":"4"}}`, "server.js": "app.listen(3000)", "tests/a.js": "exports.handler = 1"}, func(r flowRecipe, e error) bool {
			return e == nil && r.Cloud.Web && r.Cloud.Start == "node server.js" && r.Port == 3000
		}},
		{"repository template wins", "python", map[string]string{"template.yaml": "AWSTemplateFormatVersion: '2010-09-09'\nParameters:\n  Stage:\n    Type: String\n    Default: dev\n  Token:\n    Type: String\n    NoEcho: true\nResources: {}\n", "app.py": "def handler(event, context):\n  pass\n"}, func(r flowRecipe, e error) bool {
			return e == nil && r.Kind == "stack" && r.Cloud.Path == "template.yaml" && len(r.Needs) == 1 && r.Needs[0].Name == "Token"
		}},
		{"static site says what to do", "static", map[string]string{"index.html": "x"}, func(r flowRecipe, e error) bool { return e != nil && strings.Contains(e.Error(), "S3") }},
		{"serverless framework says what to do", "node", map[string]string{"package.json": "{}", "serverless.yml": "service: x"}, func(r flowRecipe, e error) bool { return e != nil && strings.Contains(e.Error(), "template.yaml") }},
	} {
		texts, files := shipTexts(tt.files)
		if r, err := deriveCloud(texts, files, flowConfig{Build: tt.build, Driver: cloudDriver}); !tt.check(r, err) {
			t.Errorf("%s: %+v %+v %v", tt.name, r, r.Cloud, err)
		}
	}
}

func TestGeneratedStackIsLeastPrivilege(t *testing.T) {
	d := flowData{Name: "shop", App: "shop-abc123", SecretNames: []string{"API_KEY"}, Config: flowConfig{Environment: "staging", Driver: cloudDriver}, Target: &targetCheck{Target: cloudTarget, Account: "123456789012", Region: "us-east-1"},
		Recipe: &flowRecipe{Kind: "function", Port: 3000, Origin: "generated", Cloud: &flowCloud{Runtime: "nodejs24.x", Handler: "run.sh", Web: true}}}
	text := d.cloudTemplate()
	for _, want := range []string{"AuthType: AWS_IAM", "Resource: !GetAtt Log.Arn", "RetentionInDays: 30", `AWS_LWA_PORT: "3000"`, "{{resolve:secretsmanager:drydock/shop-abc123/staging:SecretString:API_KEY::${SecretVersion}}}"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{`Action: "*"`, `Resource: "*"`, "Principal: \"*\"", "AdministratorAccess"} {
		if strings.Contains(text, bad) {
			t.Errorf("found %q", bad)
		}
	}
	d.Config.Expose = "public"
	if text = d.cloudTemplate(); strings.Count(text, "AWS::Lambda::Permission") != 2 || !strings.Contains(text, "InvokedViaFunctionUrl: true") {
		t.Error("a public URL needs both permissions, limited to URL calls")
	}
	// The administrator policy may not reach outside names Drydock owns.
	var policy struct {
		Statement []struct {
			Sid              string
			Action, Resource []string
		}
	}
	if err := json.Unmarshal(prettyFlow(d.deployerPolicy()), &policy); err != nil || len(policy.Statement) < 8 {
		t.Fatal(err)
	}
	for _, s := range policy.Statement {
		for _, a := range s.Action {
			if strings.Contains(a, "*") {
				t.Errorf("%s allows %s", s.Sid, a)
			}
		}
		if slices.Contains(s.Resource, "*") && s.Sid != "CheckTemplates" && s.Sid != "FindLogs" {
			t.Errorf("%s covers every resource", s.Sid)
		}
	}
}

func TestCloudRisksAreNamed(t *testing.T) {
	risks := strings.Join(cloudRisks([]byte(`{"Resources":{
"Wide":{"Type":"AWS::IAM::Role","Properties":{"Policies":[{"PolicyDocument":{"Statement":[{"Effect":"Allow","Action":["s3:GetObject","dynamodb:*"],"Resource":"*"}]}}]}},
"Admin":{"Type":"AWS::IAM::Role","Properties":{"ManagedPolicyArns":["arn:aws:iam::aws:policy/AdministratorAccess"]}},
"Fine":{"Type":"AWS::IAM::Role","Properties":{"Policies":[{"PolicyDocument":{"Statement":[{"Effect":"Allow","Action":"s3:GetObject","Resource":"*"}]}}]}},
"Open":{"Type":"AWS::EC2::SecurityGroup","Properties":{"SecurityGroupIngress":[{"CidrIp":"0.0.0.0/0"}]}},
"Url":{"Type":"AWS::Lambda::Url","Properties":{"AuthType":"NONE"}}}}`)), "\n")
	for _, want := range []string{"Wide gets broad", "Admin gets broad", "Open accepts", "function URL"} {
		if !strings.Contains(risks, want) {
			t.Errorf("missing %q in %s", want, risks)
		}
	}
	if strings.Contains(risks, "Fine") {
		t.Error("a narrow role was flagged")
	}
}

func TestAWSProblemsSayWhatToDo(t *testing.T) {
	p := awsProfile{Name: "shop"}
	for text, want := range map[string]string{
		"Error loading SSO Token: Token for shop does not exist": "SignIn",
		"An error occurred (AccessDenied) when calling the CreateChangeSet operation: User: arn:aws:sts::1:assumed-role/x is not authorized to perform: cloudformation:CreateChangeSet on resource": "AccessDenied",
		"An error occurred (ValidationError) when calling the DescribeStacks operation: Stack with id x does not exist":                                                                             "ValidationError",
	} {
		if got := awsCodeOf(awsProblem(text, p)); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
	if err := awsProblem("not authorized to perform: lambda:CreateFunction on x", p); !strings.Contains(err.Error(), "lambda:CreateFunction") {
		t.Error(err)
	}
}

func TestAWSProfilesExcludeProgramsAndHideKeys(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".aws"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(home, ".aws", name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("credentials", "[personal]\naws_access_key_id = AKIAEXAMPLE\naws_secret_access_key = topsecretvalue\n[runs-a-program]\nx = 1\n")
	write("config", "[profile personal]\nregion = eu-west-1\n[profile runs-a-program]\ncredential_process = /tmp/evil\n[profile deploy]\nrole_arn = arn:aws:iam::123456789012:role/deploy\nsource_profile = personal\n")
	got := listAWSProfiles(home)
	if len(got) != 2 || got[0].Name != "deploy" || got[0].Kind != "role" || got[1].Region != "eu-west-1" || got[1].Kind != "key" {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(string(prettyFlow(got)), "topsecretvalue") {
		t.Fatal("key material left the file")
	}
}

func TestCloudStepsStopWithoutCredentials(t *testing.T) {
	p := &flowProject{}
	w := &flowWork{flowData: flowData{Recipe: &flowRecipe{Kind: "function", Cloud: &flowCloud{}, Needs: []flowNeed{{"TOKEN", "text", "a.py"}}}, Config: flowConfig{Driver: cloudDriver}}, project: p, step: "build"}
	if out := w.cloud(context.Background()); out.state != "blocked" || !out.needs || !strings.Contains(out.detail, "TOKEN") {
		t.Fatalf("%+v", out)
	}
}

func TestModelFailuresSayWhy(t *testing.T) {
	const local, hosted = "http://127.0.0.1:8780/v1/chat/completions", "https://api.example.com/v1/chat/completions"
	for _, tt := range []struct {
		status         int
		body, endpoint string
		want, not      string
	}{
		{503, `{"error":{"message":"No account is ready yet."}}`, local, "No account is ready yet.", ""},
		{503, `{"error":"No account is ready yet."}`, local, "127.0.0.1:8780", ""},
		{401, `{"error":{"message":"Incorrect API key provided: sk-abc123"}}`, hosted, "did not accept the saved key", "sk-abc"},
		{500, "<html>oops</html>", local, "HTTP 500", "<html>"},
	} {
		err := modelHTTPError(tt.status, strings.NewReader(tt.body), tt.endpoint)
		if got := modelReason(err); !strings.Contains(got, tt.want) || tt.not != "" && strings.Contains(got, tt.not) {
			t.Errorf("%d %s: %q", tt.status, tt.body, got)
		}
	}
	_, err := (modelProvider{name: "compatible", model: "m", endpoint: "http://127.0.0.1:1/v1/chat/completions"}).complete(flowRequest(nil), fixedClient(time.Second), nil, true)
	if !strings.Contains(modelReason(err), "Nothing is running at 127.0.0.1:1") {
		t.Errorf("refused: %v", err)
	}
}

func TestStartHintNamesTheServerProblem(t *testing.T) {
	r := &flowRecipe{Kind: "service", Port: 5000}
	for _, tt := range []struct{ code, log, want string }{
		{"network", "Error response from daemon: all predefined address pools have been fully subnetted", "no free network addresses"},
		{"write", "cat: write error: No space left on device", "free disk space"},
	} {
		if got := shipStartHint(shipReport{"error": tt.code}, r, tt.log); !strings.Contains(got, tt.want) || strings.Contains(got, "port 5000") {
			t.Errorf("%s: %s", tt.code, got)
		}
	}
}

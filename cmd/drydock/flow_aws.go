package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The cloud driver deploys to an AWS account with CloudFormation. AWS then
// owns ordering, rollback and drift, and every change is previewed as a change
// set before it runs. Credentials stay with the AWS CLI on this computer.

const (
	cloudDriver = "cloudformation"
	cloudTarget = "aws-account"
	// Published by AWS for running ordinary web servers on Lambda.
	lambdaAdapter     = "arn:aws:lambda:${AWS::Region}:753240598075:layer:LambdaAdapterLayerX86:27"
	lambdaMaxUnpacked = 250 << 20
)

func (c flowConfig) clouds() bool  { return c.Driver == cloudDriver }
func (c flowConfig) managed() bool { return c.ships() || c.clouds() }

type flowCloud struct {
	// Template is the file CloudFormation receives. Path is set when it comes
	// from the repository and Body when Drydock or the workflow supplies it.
	Path, Body string `json:",omitempty"`
	Runtime    string `json:",omitempty"`
	Handler    string `json:",omitempty"`
	Start      string `json:",omitempty"` // web server command, run by the adapter
	CodeDir    string `json:",omitempty"`
	Web        bool   `json:",omitempty"`
}

var cloudTemplateName = regexp.MustCompile(`(?i)^(?:(?:infra|infrastructure|cloudformation|cfn|aws|deploy|sam)/)?(?:template|sam|sam-template|cloudformation|stack|main)\.(?:ya?ml|json|template)$`)
var cloudTemplateText = regexp.MustCompile(`(?m)AWSTemplateFormatVersion|AWS::Serverless-2016-10-31|^\s*"?Type"?:\s*"?'?AWS::[A-Z]`)

var pythonHandler = regexp.MustCompile(`(?m)^(?:async\s+)?def\s+(lambda_handler|handler)\s*\(\s*\w+(?:\s*:[^,)]+)?\s*,\s*\w+`)
var nodeHandler = regexp.MustCompile(`(?m)(?:^\s*(?:module\.)?exports\.(handler|lambdaHandler)\s*=|^\s*export\s+(?:const|let|var|async\s+function|function)\s+(handler|lambdaHandler)\b)`)

// deriveCloud finds what this project runs on AWS. A template in the
// repository always wins, because it is the team's own definition.
func deriveCloud(texts map[string]string, files []flowFile, c flowConfig) (flowRecipe, error) {
	root := c.Component
	if root == "" {
		root = "."
	}
	r := flowRecipe{Context: root, Health: c.Health, Notes: []string{}, Cloud: &flowCloud{}}
	inside := func(name string) (string, bool) {
		if root == "." {
			return name, true
		}
		return strings.CutPrefix(name, root+"/")
	}
	if c.Template != "" {
		r.Kind, r.Origin, r.Cloud.Body = "stack", "custom", c.Template
		r.Needs = templateNeeds(c.Template, "template")
		return r, nil
	}
	names := []string{}
	for name, text := range texts {
		if rel, ok := inside(name); ok && cloudTemplateName.MatchString(rel) && cloudTemplateText.MatchString(text) {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := strings.Count(a, "/") - strings.Count(b, "/"); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	if len(names) > 0 {
		r.Kind, r.Origin, r.File, r.Cloud.Path = "stack", "repository", names[0], names[0]
		r.Needs = templateNeeds(texts[names[0]], names[0])
		if len(names) > 1 {
			r.Notes = append(r.Notes, "Other templates were found and are not used: "+strings.Join(names[1:min(4, len(names))], ", ")+".")
		}
		return r, nil
	}
	for name, tool := range map[string]string{"serverless.yml": "the Serverless Framework", "serverless.yaml": "the Serverless Framework", "cdk.json": "AWS CDK"} {
		if _, ok := texts[path.Join(root, name)]; ok {
			return flowRecipe{}, errors.New("This project describes its AWS resources with " + tool + ". Drydock deploys CloudFormation and SAM templates. Export one into the repository as template.yaml, or ask me to write it.")
		}
	}
	r.Origin, r.Cloud.CodeDir = "generated", root
	r.Needs = detectNeeds(texts, root)
	// A function handler, nearest to the root first.
	type hit struct{ file, runtime, handler string }
	var hits []hit
	for name, text := range texts {
		rel, ok := inside(name)
		if !ok || strings.Count(rel, "/") > 2 || regexp.MustCompile(`(?i)(?:^|/)(?:node_modules|dist|build|tests?|__tests__|examples?|vendor)/|\.test\.|\.spec\.|_test\.py$`).MatchString(rel) {
			continue
		}
		stem := strings.TrimSuffix(rel, path.Ext(rel))
		switch path.Ext(rel) {
		case ".py":
			if m := pythonHandler.FindStringSubmatch(text); m != nil {
				hits = append(hits, hit{rel, "python3.14", strings.ReplaceAll(stem, "/", ".") + "." + m[1]})
			}
		case ".js", ".mjs", ".cjs":
			if m := nodeHandler.FindStringSubmatch(text); m != nil {
				hits = append(hits, hit{rel, "nodejs24.x", stem + "." + firstOf(m[1], m[2])})
			}
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if d := strings.Count(a.file, "/") - strings.Count(b.file, "/"); d != 0 {
			return d
		}
		return strings.Compare(a.file, b.file)
	})
	if len(hits) > 0 {
		h := hits[0]
		r.Kind, r.File, r.Cloud.Runtime, r.Cloud.Handler = "function", h.file, h.runtime, h.handler
		if len(hits) > 1 {
			more := []string{}
			for _, x := range hits[1:min(5, len(hits))] {
				more = append(more, x.file)
			}
			r.Notes = append(r.Notes, "Found more functions: "+strings.Join(more, ", ")+". This deploys only "+h.file+". Ask me for a template to deploy them all.")
		}
		return r, nil
	}
	// An ordinary web server can run on Lambda behind the web adapter.
	plain := c
	plain.Driver, plain.Dockerfile = shipDriver, ""
	list := slices.DeleteFunc(slices.Clone(files), func(f flowFile) bool { return path.Base(f.Path) == "Dockerfile" })
	base, err := deriveRecipe(texts, list, plain)
	if err != nil {
		return flowRecipe{}, err
	}
	if base.Kind == "static" {
		return flowRecipe{}, errors.New("This is a static website. Release it to a server, or ask me to write a template that hosts it on S3 and CloudFront.")
	}
	if base.Kind != "service" || c.Build != "node" && c.Build != "python" {
		return flowRecipe{}, errors.New("I found no Lambda handler or template here. Node.js and Python web apps and functions can run on Lambda directly. For anything else, choose a server or ask me to write a template.")
	}
	start := ""
	for _, line := range strings.Split(base.Dockerfile, "\n") {
		if v, ok := strings.CutPrefix(line, "CMD "); ok {
			start = v
		}
	}
	var argv []string
	if json.Unmarshal([]byte(start), &argv) == nil {
		quoted := make([]string, len(argv))
		for i, a := range argv {
			quoted[i] = shipQuote(a)
		}
		start = strings.Join(quoted, " ")
	}
	r.Cloud.Runtime = map[string]string{"node": "nodejs24.x", "python": "python3.14"}[c.Build]
	if strings.HasPrefix(start, "'npm' ") {
		// The Lambda runtime has Node.js but no npm, so run the script itself.
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		_ = json.Unmarshal([]byte(texts[path.Join(root, "package.json")]), &pkg)
		start = pkg.Scripts["start"]
		if strings.Contains(base.Dockerfile, "start:prod") {
			start = pkg.Scripts["start:prod"]
		}
	}
	start = strings.TrimPrefix(start, "'npx' ")
	if start == "" {
		return flowRecipe{}, errors.New("I could not find the command that starts this web app. Add a start script, or choose a server.")
	}
	if len(base.Volumes) > 0 {
		r.Notes = append(r.Notes, "This app stores data in local files. Lambda does not keep local files between requests, so use a server for this app or move the data to a managed database.")
	}
	r.Kind, r.Port, r.File = "function", base.Port, "run.sh"
	r.Cloud.Web, r.Cloud.Start, r.Cloud.Handler = true, start, "run.sh"
	return r, nil
}

// templateNeeds lists parameters without a default. Those have to come from
// the person deploying, and NoEcho ones are never shown again.
func templateNeeds(text, file string) []flowNeed {
	needs := []flowNeed{}
	var doc struct {
		Parameters map[string]struct {
			Type    string
			Default any
		}
	}
	if json.Unmarshal([]byte(text), &doc) == nil && doc.Parameters != nil {
		for _, name := range sortedKeys(doc.Parameters) {
			if doc.Parameters[name].Default == nil && shipEnvName.MatchString(name) {
				needs = append(needs, flowNeed{name, "text", file})
			}
		}
		return needs
	}
	in, indent, name, given := false, 0, "", false
	flush := func() {
		if name != "" && !given && len(needs) < 40 {
			needs = append(needs, flowNeed{name, "text", file})
		}
		name, given = "", false
	}
	for _, line := range strings.Split(text, "\n") {
		body := strings.TrimSpace(line)
		if body == "" || strings.HasPrefix(body, "#") {
			continue
		}
		pad := len(line) - len(strings.TrimLeft(line, " "))
		if pad == 0 {
			flush()
			in, indent = strings.HasPrefix(body, "Parameters:"), 0
			continue
		}
		if !in {
			continue
		}
		if indent == 0 {
			indent = pad
		}
		if pad == indent {
			flush()
			if key, _, ok := strings.Cut(body, ":"); ok && shipEnvName.MatchString(key) {
				name = key
			}
		} else if strings.HasPrefix(body, "Default:") {
			given = true
		}
	}
	flush()
	return needs
}

func cloudQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

// cloudTemplate writes the smallest complete stack for one function: its own
// role that can write only its own log, a log that expires, and a URL that is
// private unless the user chose public access.
func (d *flowData) cloudTemplate() string {
	c, r := d.Config, d.Recipe
	f := r.Cloud
	if f.Body != "" {
		return f.Body
	}
	if f.Path != "" {
		return ""
	}
	auth := "AWS_IAM"
	if c.Expose == "public" {
		auth = "NONE"
	}
	env := ""
	set := func(k, v string) { env += "          " + k + ": " + v + "\n" }
	if f.Web {
		set("AWS_LAMBDA_EXEC_WRAPPER", "/opt/bootstrap")
		port := cloudQuote(strconv.Itoa(r.Port))
		set("AWS_LWA_PORT", port)
		set("PORT", port)
		if r.Health != "" {
			set("AWS_LWA_READINESS_CHECK_PATH", cloudQuote(r.Health))
		}
	}
	for _, k := range sortedKeys(c.Env) {
		if k != "PORT" && !strings.HasPrefix(k, "AWS_") {
			set(k, cloudQuote(c.Env[k]))
		}
	}
	for _, k := range d.cloudSecretNames() {
		set(k, `!Sub "{{resolve:secretsmanager:`+d.cloudSecretID()+`:SecretString:`+k+`::${SecretVersion}}}"`)
	}
	if env == "" {
		set("DRYDOCK_ENVIRONMENT", cloudQuote(c.Environment))
	}
	layers := ""
	if f.Web {
		layers = "      Layers:\n        - !Sub " + cloudQuote(lambdaAdapter) + "\n"
	}
	params := ""
	if len(d.cloudSecretNames()) > 0 {
		params = "Parameters:\n  SecretVersion:\n    Type: String\n    Description: Version of the secret values this release uses\n"
	}
	out := `AWSTemplateFormatVersion: "2010-09-09"
Description: ` + cloudQuote("Deployed by Drydock: "+d.Name+" ("+c.Environment+")") + `
` + params + `Resources:
  Role:
    Type: AWS::IAM::Role
    Properties:
      AssumeRolePolicyDocument:
        Version: "2012-10-17"
        Statement:
          - Effect: Allow
            Principal: {Service: lambda.amazonaws.com}
            Action: sts:AssumeRole
      Policies:
        - PolicyName: write-own-log
          PolicyDocument:
            Version: "2012-10-17"
            Statement:
              - Effect: Allow
                Action: [logs:CreateLogStream, logs:PutLogEvents]
                Resource: !GetAtt Log.Arn
  Log:
    Type: AWS::Logs::LogGroup
    Properties:
      RetentionInDays: 30
  Function:
    Type: AWS::Lambda::Function
    Properties:
      Description: ` + cloudQuote(d.Name+" · "+c.Environment) + `
      Runtime: ` + f.Runtime + `
      Handler: ` + cloudQuote(f.Handler) + `
      Architectures: [x86_64]
      MemorySize: 512
      Timeout: 30
      Role: !GetAtt Role.Arn
      Code: ./code
      LoggingConfig:
        LogGroup: !Ref Log
` + layers + `      Environment:
        Variables:
` + env + `  Url:
    Type: AWS::Lambda::Url
    Properties:
      TargetFunctionArn: !Ref Function
      AuthType: ` + auth + "\n"
	if auth == "NONE" {
		// AWS needs both permissions for a public function URL.
		out += `  UrlAccess:
    Type: AWS::Lambda::Permission
    Properties:
      FunctionName: !Ref Function
      Action: lambda:InvokeFunctionUrl
      Principal: "*"
      FunctionUrlAuthType: NONE
  UrlInvoke:
    Type: AWS::Lambda::Permission
    Properties:
      FunctionName: !Ref Function
      Action: lambda:InvokeFunction
      Principal: "*"
      InvokedViaFunctionUrl: true
`
	}
	if c.Monitor {
		out += `  Alerts:
    Type: AWS::SNS::Topic
  ErrorAlarm:
    Type: AWS::CloudWatch::Alarm
    Properties:
      AlarmDescription: The function failed at least once in five minutes
      Namespace: AWS/Lambda
      MetricName: Errors
      Dimensions: [{Name: FunctionName, Value: !Ref Function}]
      Statistic: Sum
      Period: 300
      EvaluationPeriods: 1
      Threshold: 1
      ComparisonOperator: GreaterThanOrEqualToThreshold
      TreatMissingData: notBreaching
      AlarmActions: [!Ref Alerts]
      OKActions: [!Ref Alerts]
`
	}
	out += `Outputs:
  Url:
    Value: !GetAtt Url.FunctionUrl
  FunctionName:
    Value: !Ref Function
  LogGroup:
    Value: !Ref Log
`
	if c.Monitor {
		out += "  AlertTopic:\n    Value: !Ref Alerts\n"
	}
	return out
}
func (d *flowData) cloudSecretID() string { return "drydock/" + d.App + "/" + d.Config.Environment }
func (d *flowData) cloudSecretNames() []string {
	names := slices.Clone(d.SecretNames)
	slices.Sort(names)
	return names
}

// deployerPolicy is what an administrator can attach to the role that runs
// Drydock. It covers only stacks, roles and buckets that Drydock names.
func (d *flowData) deployerPolicy() any {
	acc, region := d.Target.Account, d.Target.Region
	arn := func(service, resource string) string {
		return "arn:aws:" + service + ":" + region + ":" + acc + ":" + resource
	}
	allow := func(id string, actions []string, resources ...string) flowMap {
		return flowMap{"Sid": id, "Effect": "Allow", "Action": actions, "Resource": resources}
	}
	pass := allow("PassOnlyToLambda", []string{"iam:PassRole"}, "arn:aws:iam::"+acc+":role/dd-*")
	pass["Condition"] = flowMap{"StringEquals": flowMap{"iam:PassedToService": "lambda.amazonaws.com"}}
	return flowMap{"Version": "2012-10-17", "Statement": []flowMap{
		allow("Stacks", []string{"cloudformation:CreateChangeSet", "cloudformation:DescribeChangeSet", "cloudformation:ExecuteChangeSet", "cloudformation:DeleteChangeSet", "cloudformation:DescribeStacks", "cloudformation:DescribeStackEvents", "cloudformation:DescribeStackResources", "cloudformation:GetTemplate", "cloudformation:DeleteStack"}, arn("cloudformation", "stack/dd-*"), arn("cloudformation", "stack/drydock-artifacts/*"), "arn:aws:cloudformation:"+region+":aws:transform/Serverless-2016-10-31"),
		allow("CheckTemplates", []string{"cloudformation:ValidateTemplate"}, "*"),
		allow("ArtifactBucket", []string{"s3:CreateBucket", "s3:ListBucket", "s3:GetBucketLocation", "s3:GetObject", "s3:PutObject", "s3:PutEncryptionConfiguration", "s3:PutBucketPublicAccessBlock", "s3:PutLifecycleConfiguration", "s3:PutBucketPolicy"}, "arn:aws:s3:::drydock-"+acc+"-*", "arn:aws:s3:::drydock-"+acc+"-*/*"),
		allow("Functions", []string{"lambda:CreateFunction", "lambda:UpdateFunctionCode", "lambda:UpdateFunctionConfiguration", "lambda:DeleteFunction", "lambda:GetFunction", "lambda:GetFunctionConfiguration", "lambda:InvokeFunction", "lambda:CreateFunctionUrlConfig", "lambda:UpdateFunctionUrlConfig", "lambda:DeleteFunctionUrlConfig", "lambda:GetFunctionUrlConfig", "lambda:AddPermission", "lambda:RemovePermission", "lambda:GetPolicy", "lambda:TagResource", "lambda:ListTags"}, arn("lambda", "function:dd-*")),
		allow("WebAdapterLayer", []string{"lambda:GetLayerVersion"}, "arn:aws:lambda:"+region+":753240598075:layer:LambdaAdapterLayerX86:*"),
		allow("FunctionRoles", []string{"iam:CreateRole", "iam:DeleteRole", "iam:GetRole", "iam:PutRolePolicy", "iam:DeleteRolePolicy", "iam:GetRolePolicy", "iam:TagRole"}, "arn:aws:iam::"+acc+":role/dd-*"),
		pass,
		allow("Logs", []string{"logs:CreateLogGroup", "logs:DeleteLogGroup", "logs:PutRetentionPolicy", "logs:FilterLogEvents", "logs:TagResource", "logs:ListTagsForResource"}, arn("logs", "log-group:dd-*")),
		allow("FindLogs", []string{"logs:DescribeLogGroups", "cloudwatch:GetMetricStatistics"}, "*"),
		allow("SecretValues", []string{"secretsmanager:CreateSecret", "secretsmanager:PutSecretValue", "secretsmanager:GetSecretValue", "secretsmanager:DescribeSecret", "secretsmanager:TagResource"}, arn("secretsmanager", "secret:drydock/*")),
		allow("Alarms", []string{"cloudwatch:PutMetricAlarm", "cloudwatch:DeleteAlarms", "cloudwatch:DescribeAlarms", "sns:CreateTopic", "sns:DeleteTopic", "sns:GetTopicAttributes", "sns:SetTopicAttributes", "sns:Subscribe"}, arn("cloudwatch", "alarm:dd-*"), arn("sns", "dd-*")),
	}}
}

// ---- AWS CLI ----

type awsCall func(ctx context.Context, dir string, args []string, input any) ([]byte, error)

var awsDenied = regexp.MustCompile(`(?i)not authorized to perform:? ([a-z0-9-]+:[A-Za-z*]+)`)
var awsCodeText = regexp.MustCompile(`(?s)An error occurred \(([A-Za-z0-9.]+)\) when calling the \w+ operation[^:]*: (.*)`)

type awsError struct{ Code, Text string }

func (e *awsError) Error() string { return e.Text }

func awsProblem(stderr string, profile awsProfile) error {
	low := strings.ToLower(stderr)
	text := strings.TrimSpace(cleanTerminalLine(strings.ReplaceAll(stderr, "\n", " ")))
	switch {
	case strings.Contains(low, "sso") && (strings.Contains(low, "expired") || strings.Contains(low, "token") || strings.Contains(low, "login")), strings.Contains(low, "expiredtoken"), strings.Contains(low, "security token included in the request is expired"):
		return &awsError{"SignIn", "Your AWS sign-in expired. Choose Sign in to AWS on this card, or run: aws sso login --profile " + profile.Name}
	case strings.Contains(low, "unable to locate credentials"), strings.Contains(low, "invalidclienttokenid"), strings.Contains(low, "partial credentials"):
		return &awsError{"SignIn", "AWS did not accept the credentials for the profile " + profile.Name + ". Check that profile in your terminal, then try again."}
	case strings.Contains(low, "could not connect to the endpoint"), strings.Contains(low, "connect timeout"):
		return &awsError{"Network", "This computer could not reach AWS. Check your network connection and region."}
	}
	code := ""
	if m := awsCodeText.FindStringSubmatch(text); m != nil {
		code, text = m[1], m[2]
	}
	if m := awsDenied.FindStringSubmatch(text); m != nil {
		return &awsError{"AccessDenied", "Your AWS role is not allowed to do this: " + m[1] + ". Ask an administrator to add it. The exact policy Drydock needs is in Files, under aws/deployer-policy.json."}
	}
	return &awsError{code, flowClip(safeFlowText(firstOf(text, "The AWS command did not finish.")), 500)}
}
func awsCodeOf(err error) string {
	var e *awsError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func (d *flowData) awsCLI() (awsCall, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("Drydock could not find your home folder.")
	}
	return awsRunner(home, d.Target.AWSProfile, d.Target.Region)
}
func awsRunner(home, name, region string) (awsCall, error) {
	cli := trustedAWSCLI()
	if cli == "" {
		return nil, errors.New("The AWS CLI version 2 is not installed on this computer. Install it, then try again.")
	}
	profile, err := findAWSProfile(home, name)
	if err != nil {
		return nil, err
	}
	if !awsCommercialRegion.MatchString(region) {
		return nil, errors.New("Choose an AWS region such as us-east-1.")
	}
	return func(ctx context.Context, dir string, args []string, input any) ([]byte, error) {
		env := []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "AWS_EC2_METADATA_DISABLED=true", "AWS_IGNORE_CONFIGURED_ENDPOINT_URLS=true", "AWS_MAX_ATTEMPTS=4", "AWS_RETRY_MODE=standard", "LC_ALL=C"}
		if t := os.Getenv("TMPDIR"); t != "" {
			env = append(env, "TMPDIR="+t)
		}
		if profile.SSO != nil {
			f, err := os.CreateTemp("", "drydock-aws-profile-*")
			if err != nil {
				return nil, errors.New("Could not prepare the AWS profile.")
			}
			defer os.Remove(f.Name())
			_, err = io.WriteString(f, isolatedAWSConfig(*profile.SSO, region))
			if e := f.Close(); err != nil || e != nil {
				return nil, errors.New("Could not prepare the AWS profile.")
			}
			env = append(env, "AWS_CONFIG_FILE="+f.Name(), "AWS_SHARED_CREDENTIALS_FILE=/dev/null")
		}
		args = append(slices.Clone(args), "--profile", profile.Name, "--region", region, "--output", "json", "--no-cli-pager", "--no-cli-auto-prompt", "--cli-connect-timeout", "10", "--cli-read-timeout", "60")
		if input != nil {
			// Arguments are visible to every process on the computer, so values
			// travel in a file only this account can read. The CLI reads it
			// twice, which rules out a pipe.
			f, err := os.CreateTemp("", "drydock-aws-input-*")
			if err != nil {
				return nil, errors.New("Could not prepare the AWS request.")
			}
			defer os.Remove(f.Name())
			err = json.NewEncoder(f).Encode(input)
			if e := f.Close(); err != nil || e != nil {
				return nil, errors.New("Could not prepare the AWS request.")
			}
			args = append(args, "--cli-input-json", "file://"+f.Name())
		}
		cmd := exec.CommandContext(ctx, cli, args...)
		cmd.Env, cmd.Dir = env, dir
		var out bytes.Buffer
		var problem boundedTerminalWriter
		cmd.Stdout, cmd.Stderr = &out, &problem
		cmd.WaitDelay = 3 * time.Second
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return out.Bytes(), awsProblem(string(problem.text), profile)
		}
		return out.Bytes(), nil
	}, nil
}

// awsProfile is one named sign-in from the user's own AWS configuration.
// Drydock reads names and account hints, never key material.
type awsProfile struct {
	Name, Region, Kind string // Kind is sso, role or key
	SSO                *awsSSOProfile
}

var awsAnyProfile = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$`)

func listAWSProfiles(home string) []awsProfile {
	out := []awsProfile{}
	seen := map[string]bool{}
	sso, _ := getAWSProfiles(home)
	for i := range sso {
		seen[sso[i].Name] = true
		out = append(out, awsProfile{sso[i].Name, sso[i].Region, "sso", &sso[i]})
	}
	read := func(name string) string {
		info, err := os.Stat(filepath.Join(home, ".aws", name))
		if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
			return ""
		}
		b, _ := os.ReadFile(filepath.Join(home, ".aws", name))
		return string(b)
	}
	config := parseAWSIni(read("config"))
	keys := map[string]bool{}
	for _, line := range strings.Split(read("credentials"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			keys[strings.TrimSpace(line[1:len(line)-1])] = true
		}
	}
	section := func(name string) map[string]string {
		if name == "default" {
			return config["default"]
		}
		return config["profile "+name]
	}
	names := []string{}
	for k := range keys {
		names = append(names, k)
	}
	for k := range config {
		if n, ok := strings.CutPrefix(k, "profile "); ok {
			names = append(names, n)
		} else if k == "default" {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		f := section(name)
		// credential_process starts another program, so it stays unsupported.
		if seen[name] || !awsAnyProfile.MatchString(name) || f["credential_process"] != "" || f["sso_start_url"] != "" || f["sso_session"] != "" {
			continue
		}
		kind := ""
		switch {
		case f["role_arn"] != "" && f["source_profile"] != "":
			kind = "role"
		case keys[name] || f["aws_access_key_id"] != "":
			kind = "key"
		default:
			continue
		}
		region := f["region"]
		if !awsCommercialRegion.MatchString(region) {
			region = ""
		}
		out = append(out, awsProfile{name, region, kind, nil})
	}
	return out[:min(len(out), 60)]
}
func findAWSProfile(home, name string) (awsProfile, error) {
	for _, p := range listAWSProfiles(home) {
		if p.Name == name {
			return p, nil
		}
	}
	return awsProfile{}, errors.New("The AWS profile " + flowClip(name, 64) + " is no longer set up on this computer.")
}

// checkAWSAccount proves who the profile is. The answer is bound to the
// project, and every later step compares against it.
func checkAWSAccount(ctx context.Context, check *targetCheck) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	call, err := awsRunner(home, check.AWSProfile, check.Region)
	if err != nil {
		return err
	}
	out, err := call(ctx, "", []string{"sts", "get-caller-identity"}, nil)
	if err != nil {
		return err
	}
	var id struct{ Account, Arn string }
	if json.Unmarshal(out, &id) != nil || !awsAccountID.MatchString(id.Account) {
		return errors.New("AWS did not return an account for this profile.")
	}
	if strings.HasSuffix(id.Arn, ":root") {
		return errors.New("This profile signs in as the account's root user. Use an IAM Identity Center or IAM role instead.")
	}
	who := id.Arn[strings.LastIndexByte(id.Arn, ':')+1:]
	if parts := strings.Split(who, "/"); parts[0] == "assumed-role" && len(parts) > 1 {
		who = parts[1]
	}
	profile, _ := findAWSProfile(home, check.AWSProfile)
	check.Account, check.Role, check.Reachable, check.Ready, check.Gaps = id.Account, flowClip(who, 100), true, true, []string{}
	check.SSHAuth = ""
	if profile.Kind == "key" {
		check.Gaps = append(check.Gaps, "This profile uses a long-lived access key. A role from IAM Identity Center is safer.")
	}
	return nil
}

func (w *flowWork) sameAccount(ctx context.Context) (awsCall, error) {
	now := targetCheck{Target: cloudTarget, AWSProfile: w.Target.AWSProfile, Region: w.Target.Region}
	if err := checkAWSAccount(ctx, &now); err != nil {
		return nil, err
	}
	if now.Account != w.Target.Account {
		return nil, errors.New("This AWS profile now signs in to another account. Choose the account again before continuing.")
	}
	return w.awsCLI()
}

// ---- packaging on this computer ----

func localTool(name string) string {
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil && filepath.IsAbs(p) {
		return p
	}
	return ""
}

func (w *flowWork) localRun(ctx context.Context, l *shipLog, dir string, argv ...string) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	home, _ := os.UserHomeDir()
	cmd.Env = []string{"HOME=" + home, "PATH=" + filepath.Dir(argv[0]) + ":/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin", "LC_ALL=C", "CI=1", "PIP_DISABLE_PIP_VERSION_CHECK=1", "PIP_NO_INPUT=1"}
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "PIP_CERT", "DOCKER_HOST", "DOCKER_CONFIG", "TMPDIR"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.WaitDelay = 5 * time.Second
	done := make(chan struct{})
	go func() { defer close(done); eachLine(pr, l.line) }()
	err := cmd.Run()
	pw.Close()
	<-done
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
func eachLine(r io.Reader, line func(string)) {
	var pending []byte
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		pending = append(pending, buf[:n]...)
		for {
			i := bytes.IndexByte(pending, '\n')
			if i < 0 {
				break
			}
			line(flowClip(cleanTerminalLine(strings.TrimRight(string(pending[:i]), "\r")), 600))
			pending = pending[i+1:]
		}
		if err != nil || len(pending) > 1<<20 {
			if len(pending) > 0 {
				line(flowClip(cleanTerminalLine(string(pending)), 600))
				pending = nil
			}
			if err != nil {
				return
			}
		}
	}
}

// cloudInstall adds the packages a function needs, built for Lambda rather
// than for this computer. Docker gives exact results. Without it only prebuilt
// packages are accepted, because locally compiled ones would not load.
func (w *flowWork) cloudInstall(ctx context.Context, l *shipLog, dir, runtimeName string) error {
	has := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	node, python := has("package.json"), has("requirements.txt")
	if !node && !python {
		return nil
	}
	build := false
	if node {
		var pkg struct{ Scripts, Dependencies map[string]string }
		b, _ := os.ReadFile(filepath.Join(dir, "package.json"))
		_ = json.Unmarshal(b, &pkg)
		build = pkg.Scripts["build"] != ""
		if len(pkg.Dependencies) == 0 && !build {
			return nil
		}
	}
	if runtimeName == "" {
		runtimeName = "nodejs24.x"
		if python {
			runtimeName = "python3.14"
		}
	}
	image := "public.ecr.aws/sam/build-" + runtimeName + ":latest-x86_64"
	script := "python -m pip install -r requirements.txt -t . --upgrade --no-compile"
	if node {
		script = "if [ -f package-lock.json ]; then npm ci; else npm install; fi"
		if build {
			script += " && npm run build"
		}
		script += " && npm prune --omit=dev"
	}
	if docker := localTool("docker"); docker != "" {
		w.log("command", "docker", "docker run --rm "+image+" sh -c \""+script+"\"")
		if exec.CommandContext(ctx, docker, "image", "inspect", image).Run() == nil || w.localRun(ctx, l, dir, docker, "pull", "--platform", "linux/amd64", image) == nil {
			argv := []string{docker, "run", "--rm", "--platform", "linux/amd64", "-v", dir + ":/var/task", "-w", "/var/task", "-e", "HOME=/tmp"}
			if runtime.GOOS == "linux" {
				argv = append(argv, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
			}
			return w.localRun(ctx, l, dir, append(argv, image, "sh", "-c", script)...)
		}
		w.log("output", "docker", "Docker could not provide the AWS build image. Using the tools on this computer instead.")
	}
	if python {
		pip := localTool("python3")
		if pip == "" {
			return errors.New("Start Docker Desktop or install Python 3, so Drydock can add this app's packages.")
		}
		version := strings.TrimPrefix(runtimeName, "python")
		w.log("command", "python", "pip install -r requirements.txt --platform manylinux2014_x86_64 --only-binary=:all:")
		return w.localRun(ctx, l, dir, pip, "-m", "pip", "install", "-r", "requirements.txt", "-t", ".", "--upgrade", "--no-compile", "--platform", "manylinux2014_x86_64", "--platform", "manylinux_2_28_x86_64", "--implementation", "cp", "--python-version", version, "--only-binary=:all:")
	}
	npm := localTool("npm")
	if npm == "" {
		return errors.New("Start Docker Desktop or install Node.js, so Drydock can add this app's packages.")
	}
	if build {
		return errors.New("This app has a build script. Start Docker Desktop so Drydock can run it in isolation, then try again.")
	}
	verb := "install"
	if has("package-lock.json") {
		verb = "ci"
	}
	w.log("command", "node", "npm "+verb+" --omit=dev --ignore-scripts")
	return w.localRun(ctx, l, dir, npm, verb, "--omit=dev", "--ignore-scripts", "--no-audit", "--no-fund", "--os=linux", "--cpu=x64")
}

func registerAWSDeploy(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/cloud/aws/accounts", func(w http.ResponseWriter, r *http.Request) {
		if !integrationRead(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		type item struct{ Name, Region, Kind string }
		out := []item{}
		home, err := os.UserHomeDir()
		if err == nil {
			for _, p := range listAWSProfiles(home) {
				out = append(out, item{p.Name, p.Region, p.Kind})
			}
		}
		conversationJSON(w, flowMap{"CLI": trustedAWSCLI() != "", "Profiles": out})
	})
	busy := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/cloud/aws/login", func(w http.ResponseWriter, r *http.Request) {
		if !dockerLocalOrigin(r) {
			http.Error(w, "Local workspace request required.", 403)
			return
		}
		var in struct{ Profile string }
		if !decodeLocalJSON(w, r, &in) {
			return
		}
		home, err := os.UserHomeDir()
		if err != nil {
			http.Error(w, "Drydock could not find your home folder.", 409)
			return
		}
		p, err := findAWSProfile(home, in.Profile)
		if err != nil || p.Kind != "sso" {
			http.Error(w, "This profile doesn't use AWS sign-in. Update its credentials in your terminal.", 409)
			return
		}
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			http.Error(w, "A sign-in is already open in your browser.", 409)
			return
		}
		// The AWS CLI opens AWS's own page in the browser. Drydock never sees
		// the password or the token.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, trustedAWSCLI(), "sso", "login", "--profile", p.Name)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "LC_ALL=C"}
		for _, k := range []string{"DISPLAY", "WAYLAND_DISPLAY", "XDG_RUNTIME_DIR", "BROWSER"} {
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		if err := cmd.Run(); err != nil {
			http.Error(w, "The AWS sign-in was not finished. Try again, or run: aws sso login --profile "+p.Name, 409)
			return
		}
		conversationJSON(w, map[string]bool{"SignedIn": true})
	})
}

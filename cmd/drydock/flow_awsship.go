package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (w *flowWork) cloud(ctx context.Context) flowOutcome {
	if w.Recipe == nil || w.Recipe.Cloud == nil {
		return flowBlocked(firstOf(w.RecipeError, "I could not work out how to run this project on AWS."))
	}
	if needs := w.openNeeds(); len(needs) > 0 {
		names := []string{}
		for _, n := range needs {
			names = append(names, n.Name)
		}
		out := flowBlocked("This needs values before it can be deployed: " + strings.Join(names, ", ") + ". Enter them to continue.")
		out.needs = true
		return out
	}
	call, err := w.sameAccount(ctx)
	if err != nil {
		return flowBlocked(err.Error())
	}
	switch w.step {
	case "build":
		return w.cloudBuild(ctx, call)
	case "plan":
		return w.cloudPlan(ctx, call)
	case "release":
		return w.cloudRelease(ctx, call)
	}
	return flowBlocked("This step is not available for AWS.")
}

func (d *flowData) cloudBucket() string { return "drydock-" + d.Target.Account + "-" + d.Target.Region }
func (d *flowData) cloudTemplateKey(image string) string {
	return d.shipName() + "/templates/" + strings.TrimPrefix(image, "sha256:") + ".json"
}
func (d *flowData) cloudTemplateURL(image string) string {
	return "https://" + d.cloudBucket() + ".s3." + d.Target.Region + ".amazonaws.com/" + d.cloudTemplateKey(image)
}
func (d *flowData) cloudWhere() string {
	return "AWS account " + d.Target.Account + " in " + d.Target.Region
}

const artifactStack = "drydock-artifacts"

// The bucket holds packaged code for releases and rollbacks. It is private,
// encrypted, refuses plain HTTP and expires old packages.
func artifactTemplate(bucket string) string {
	return string(prettyFlow(flowMap{"AWSTemplateFormatVersion": "2010-09-09", "Description": "Private packages for Drydock releases", "Resources": flowMap{
		"Bucket": flowMap{"Type": "AWS::S3::Bucket", "DeletionPolicy": "Retain", "UpdateReplacePolicy": "Retain", "Properties": flowMap{
			"BucketName":                     bucket,
			"BucketEncryption":               flowMap{"ServerSideEncryptionConfiguration": []flowMap{{"ServerSideEncryptionByDefault": flowMap{"SSEAlgorithm": "AES256"}}}},
			"PublicAccessBlockConfiguration": flowMap{"BlockPublicAcls": true, "BlockPublicPolicy": true, "IgnorePublicAcls": true, "RestrictPublicBuckets": true},
			"LifecycleConfiguration":         flowMap{"Rules": []flowMap{{"Id": "expire-old-packages", "Status": "Enabled", "ExpirationInDays": 180}}},
		}},
		"Policy": flowMap{"Type": "AWS::S3::BucketPolicy", "Properties": flowMap{"Bucket": flowMap{"Ref": "Bucket"}, "PolicyDocument": flowMap{"Version": "2012-10-17", "Statement": []flowMap{{
			"Effect": "Deny", "Principal": "*", "Action": "s3:*", "Resource": []flowMap{{"Fn::GetAtt": []string{"Bucket", "Arn"}}, {"Fn::Sub": "${Bucket.Arn}/*"}}, "Condition": flowMap{"Bool": flowMap{"aws:SecureTransport": "false"}},
		}}}}},
	}}))
}

var cloudCodePath = regexp.MustCompile(`(?m)^\s*"?(?:CodeUri|Code|ContentUri|Content)"?:\s*["']?(\.{0,2}[A-Za-z0-9_][A-Za-z0-9_./-]*|\./[A-Za-z0-9_./-]+|\.)/?["']?\s*,?\s*$`)
var cloudRuntime = regexp.MustCompile(`(?m)^\s*"?Runtime"?:\s*["']?((?:nodejs|python)[0-9.]+x?)`)

func (w *flowWork) cloudBuild(ctx context.Context, call awsCall) flowOutcome {
	var pack bytes.Buffer
	files, withheld, err := w.shipArchive(&pack)
	if err != nil {
		return flowBlocked(err.Error())
	}
	r := w.Recipe
	template := w.cloudTemplate()
	binding := digestString(template + digestString(pack.String()) + w.shipName() + w.Target.Account + w.Target.Region)
	bucket := w.cloudBucket()
	if w.ticket == nil {
		w.log("command", "aws", "aws sts get-caller-identity")
		w.log("result", "aws", "Signed in to "+w.Target.Account+" as "+w.Target.Role+".")
		_, err := call(ctx, "", []string{"s3api", "head-bucket", "--bucket", bucket, "--expected-bucket-owner", w.Target.Account}, nil)
		state := "ready"
		if err != nil {
			if code := awsCodeOf(err); code == "404" || code == "NoSuchBucket" {
				state = "create"
			} else if code == "403" {
				return flowBlocked("The bucket " + bucket + " exists, but this role can't use it. Ask an administrator to allow it. The policy Drydock needs is in Files, under aws/deployer-policy.json.")
			} else {
				return flowBlocked(err.Error())
			}
		}
		what := map[string]string{"repository": "the template " + r.File, "generated": "a Lambda function from " + r.File, "custom": "the template from this workflow"}[r.Origin]
		if r.Cloud.Web {
			what = "this web app as a Lambda function"
		}
		detail := fmt.Sprintf("Package %s for %s.\n%d files · revision %s · packages are installed on this computer, in Docker when it is available", what, w.cloudWhere(), files, w.Revision[:12])
		if state == "create" {
			detail += "\nCreate a private bucket for packages: " + bucket + ". This is needed once per region."
		} else {
			detail += "\nUpload the package to your private bucket " + bucket + "."
		}
		if len(withheld) > 0 {
			detail += "\nLeft out because they can hold credentials: " + strings.Join(withheld[:min(4, len(withheld))], ", ")
		}
		for _, n := range r.Notes {
			detail += "\n" + n
		}
		detail += "\nNo application resources are created yet."
		return flowApproval("Package the app for AWS", detail, flowTicket{token: state, binding: binding}, time.Now().Add(15*time.Minute))
	}
	if w.ticket.binding != binding {
		return flowBlocked(errChanged.Error())
	}
	dir, err := os.MkdirTemp("", "drydock-aws-*")
	if err != nil {
		return flowBlocked("Could not create a temporary folder for the package.")
	}
	defer os.RemoveAll(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return flowBlocked("Could not open the temporary folder.")
	}
	code := filepath.Join(dir, "code")
	if err := unpackShip(&pack, code); err != nil {
		return flowBlocked(err.Error())
	}
	l := w.shipLogger("aws")
	fail := func(text string) flowOutcome {
		l.close("build")
		w.shipFailure(l)
		return flowBlocked(text)
	}
	if w.ticket.token == "create" {
		w.log("command", "aws", "aws cloudformation create-stack --stack-name "+artifactStack)
		if err := w.cloudBootstrap(ctx, call, bucket); err != nil {
			return fail("The package bucket could not be created. " + err.Error())
		}
		w.log("result", "aws", "Created the private bucket "+bucket+".")
	}
	file := filepath.Join(dir, "template.yaml")
	if r.Cloud.Path != "" {
		rel := r.Cloud.Path
		if r.Context != "." {
			rel = strings.TrimPrefix(rel, r.Context+"/")
		}
		file = filepath.Join(code, filepath.FromSlash(rel))
		b, err := os.ReadFile(file)
		if err != nil {
			return fail("The template " + r.Cloud.Path + " is missing from the source.")
		}
		template = string(b)
	} else if r.Origin == "custom" {
		file = filepath.Join(code, "drydock-template.yaml")
	}
	if r.Cloud.Path == "" {
		if err := os.WriteFile(file, []byte(template), 0600); err != nil {
			return fail("Could not write the template.")
		}
	}
	runtimeName := r.Cloud.Runtime
	if m := cloudRuntime.FindStringSubmatch(template); m != nil && runtimeName == "" {
		runtimeName = m[1]
	}
	seen := map[string]bool{}
	for _, m := range cloudCodePath.FindAllStringSubmatch(template, 30) {
		folder := filepath.Join(filepath.Dir(file), filepath.FromSlash(m[1]))
		info, err := os.Stat(folder)
		if err != nil || !info.IsDir() || seen[folder] || folder != dir && !strings.HasPrefix(folder, code) {
			continue
		}
		seen[folder] = true
		if err := w.cloudInstall(ctx, l, folder, runtimeName); err != nil {
			if ctx.Err() != nil {
				return fail("Packaging was interrupted. Nothing was deployed.")
			}
			hint := err.Error()
			if strings.HasPrefix(hint, "exit status") {
				hint = shipBuildHint(l.tail(120))
			}
			return fail("The app's packages could not be installed. " + hint + " Nothing was deployed.")
		}
		if size := folderSize(folder); size > lambdaMaxUnpacked {
			return fail("The package is " + shipBytes(size) + ". Lambda accepts up to 250 MB. Remove large files or unused packages, or run this app on a server.")
		}
	}
	if r.Cloud.Web {
		if err := os.WriteFile(filepath.Join(code, "run.sh"), []byte(cloudRunScript(code, r.Cloud.Start)), 0755); err != nil {
			return fail("Could not write the start script.")
		}
	}
	steadyTimes(dir)
	out := filepath.Join(dir, "packaged.json")
	w.log("command", "aws", "aws cloudformation package --template-file "+filepath.Base(file)+" --s3-bucket "+bucket)
	if _, err := call(ctx, dir, []string{"cloudformation", "package", "--template-file", file, "--s3-bucket", bucket, "--s3-prefix", w.shipName() + "/code", "--use-json", "--output-template-file", out}, nil); err != nil {
		return fail("AWS could not package the app. " + err.Error())
	}
	packaged, err := os.ReadFile(out)
	if err != nil || len(packaged) > 1<<20 {
		return fail("The packaged template is missing or larger than 1 MB.")
	}
	image := "sha256:" + digestString(string(packaged))
	if _, err := call(ctx, dir, []string{"s3api", "put-object", "--bucket", bucket, "--key", w.cloudTemplateKey(image), "--body", out, "--content-type", "application/json", "--expected-bucket-owner", w.Target.Account}, nil); err != nil {
		return fail("The template could not be uploaded. " + err.Error())
	}
	if err := writeFlow(w.project.dir, "runs/"+w.Run+"/aws-template.json", packaged); err != nil {
		return fail("Could not save the packaged template.")
	}
	w.log("command", "aws", "aws cloudformation validate-template")
	if _, err := call(ctx, "", []string{"cloudformation", "validate-template", "--template-url", w.cloudTemplateURL(image)}, nil); err != nil {
		return fail("AWS rejected the template. " + err.Error())
	}
	l.close("build")
	return flowOutcome{state: "verified", detail: "Packaged and checked by CloudFormation · " + image[7:19], image: image}
}

func (w *flowWork) cloudBootstrap(ctx context.Context, call awsCall, bucket string) error {
	_, err := call(ctx, "", []string{"cloudformation", "create-stack"}, flowMap{"StackName": artifactStack, "TemplateBody": artifactTemplate(bucket), "OnFailure": "DELETE", "Tags": []flowMap{{"Key": "drydock", "Value": "artifacts"}}})
	if err != nil && awsCodeOf(err) != "AlreadyExistsException" {
		return err
	}
	status, _, why, err := w.cloudWait(ctx, call, artifactStack, "", nil)
	if err != nil {
		return err
	}
	if !cloudHealthy(status) {
		return errors.New(firstOf(why, "CloudFormation reported "+status+"."))
	}
	return nil
}

func unpackShip(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return errChanged
	}
	root, err := func() (*os.Root, error) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		return os.OpenRoot(dir)
	}()
	if err != nil {
		return err
	}
	defer root.Close()
	for t := tar.NewReader(gz); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errChanged
		}
		name, ok := strings.CutPrefix(h.Name, "ctx/")
		if !ok {
			continue
		}
		if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
			return err
		}
		if h.Typeflag == tar.TypeSymlink {
			_ = root.Symlink(h.Linkname, name)
			continue
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0755)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, t)
		if e := f.Close(); err != nil || e != nil {
			return errors.New("Could not write the package files.")
		}
	}
}

// The same code must give the same package, so AWS can say "no changes".
func steadyTimes(dir string) {
	then := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = filepath.WalkDir(dir, func(name string, e os.DirEntry, err error) error {
		if err == nil && e.Type()&os.ModeSymlink == 0 {
			_ = os.Chtimes(name, then, then)
		}
		return nil
	})
}
func folderSize(dir string) (total int64) {
	_ = filepath.WalkDir(dir, func(_ string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if info, err := e.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

// cloudRunScript starts a web server inside Lambda. Packaging replaces links
// with copies, so a command from node_modules/.bin is run from its real file.
func cloudRunScript(dir, start string) string {
	word, rest, _ := strings.Cut(start, " ")
	if name := strings.Trim(word, "'"); shipOutput.MatchString(name) && !strings.Contains(name, "/") {
		if real, err := filepath.EvalSymlinks(filepath.Join(dir, "node_modules", ".bin", name)); err == nil {
			if rel, err := filepath.Rel(dir, real); err == nil && !strings.HasPrefix(rel, "..") {
				start = "node " + shipQuote(filepath.ToSlash(rel)) + " " + rest
			}
		}
		if name == "gunicorn" || name == "uvicorn" || name == "hypercorn" || name == "waitress-serve" {
			// Console scripts carry the path of the Python that installed them.
			start = "python -m " + strings.TrimSuffix(name, "-serve") + " " + rest
		}
	}
	return "#!/bin/bash\ncd \"$LAMBDA_TASK_ROOT\"\nexport PATH=\"$LAMBDA_TASK_ROOT/node_modules/.bin:$PATH\" PYTHONPATH=\"$LAMBDA_TASK_ROOT${PYTHONPATH:+:$PYTHONPATH}\"\nexec " + strings.TrimSpace(start) + "\n"
}

// ---- stack state ----

type cloudStack struct {
	StackId, StackStatus, StackStatusReason string
	Outputs                                 []struct{ OutputKey, OutputValue string }
	Parameters                              []struct{ ParameterKey string }
}

func (s *cloudStack) output(names ...string) string {
	for _, n := range names {
		for _, o := range s.Outputs {
			if strings.EqualFold(o.OutputKey, n) {
				return o.OutputValue
			}
		}
	}
	return ""
}
func (s *cloudStack) url() string {
	if v := s.output("Url", "ApiUrl", "Endpoint", "ApiEndpoint", "WebsiteUrl", "FunctionUrl", "ServiceUrl"); strings.HasPrefix(v, "https://") {
		return v
	}
	for _, o := range s.Outputs {
		if strings.HasPrefix(o.OutputValue, "https://") || strings.HasPrefix(o.OutputValue, "http://") {
			return o.OutputValue
		}
	}
	return ""
}
func readStack(ctx context.Context, call awsCall, name string) (*cloudStack, error) {
	out, err := call(ctx, "", []string{"cloudformation", "describe-stacks", "--stack-name", name}, nil)
	if err != nil {
		if awsCodeOf(err) == "ValidationError" && strings.Contains(err.Error(), "does not exist") {
			return nil, nil
		}
		return nil, err
	}
	var v struct{ Stacks []cloudStack }
	if json.Unmarshal(out, &v) != nil || len(v.Stacks) != 1 {
		return nil, errors.New("AWS returned an unexpected stack description.")
	}
	return &v.Stacks[0], nil
}
func cloudHealthy(status string) bool {
	return status == "CREATE_COMPLETE" || status == "UPDATE_COMPLETE" || status == "UPDATE_COMPLETE_CLEANUP_IN_PROGRESS"
}

// cloudWait follows a stack until AWS settles it, and reports the first
// resource that failed, which is nearly always the actual cause.
func (w *flowWork) cloudWait(ctx context.Context, call awsCall, stack, token string, line func(string)) (status string, last *cloudStack, why string, err error) {
	seen := map[string]bool{}
	misses := 0
	for {
		s, e := readStack(ctx, call, stack)
		if ctx.Err() != nil {
			return "", last, why, ctx.Err()
		}
		if e != nil || s == nil {
			if misses++; misses > 8 {
				if e == nil {
					e = errors.New("The stack no longer exists.")
				}
				return "", last, why, e
			}
		} else {
			misses, last = 0, s
			out, e := call(ctx, "", []string{"cloudformation", "describe-stack-events", "--stack-name", s.StackId, "--no-paginate"}, nil)
			var v struct {
				StackEvents []struct{ EventId, LogicalResourceId, ResourceType, ResourceStatus, ResourceStatusReason, ClientRequestToken string }
			}
			if e == nil && json.Unmarshal(out, &v) == nil {
				slices.Reverse(v.StackEvents)
				for _, x := range v.StackEvents {
					if seen[x.EventId] || token != "" && x.ClientRequestToken != token {
						continue
					}
					seen[x.EventId] = true
					if strings.HasSuffix(x.ResourceStatus, "_FAILED") && why == "" && !strings.Contains(x.ResourceStatusReason, "cancelled") {
						why = x.LogicalResourceId + " (" + x.ResourceType + "): " + firstOf(flowClip(safeFlowText(x.ResourceStatusReason), 400), x.ResourceStatus)
						if m := awsDenied.FindStringSubmatch(x.ResourceStatusReason); m != nil {
							why = "Your AWS role is not allowed to do this: " + m[1] + ". Ask an administrator to add it. The policy Drydock needs is in Files, under aws/deployer-policy.json."
						}
					}
					if line != nil {
						line(x.ResourceStatus + " " + x.LogicalResourceId + " " + x.ResourceType)
					}
				}
			}
			if !strings.HasSuffix(s.StackStatus, "_IN_PROGRESS") || s.StackStatus == "UPDATE_COMPLETE_CLEANUP_IN_PROGRESS" {
				return s.StackStatus, s, why, nil
			}
		}
		select {
		case <-ctx.Done():
			return "", last, why, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// ---- preview ----

type cloudChangeSet struct {
	ChangeSetId, StackId, Status, StatusReason, ExecutionStatus string
	Changes                                                     []struct {
		ResourceChange struct{ Action, LogicalResourceId, ResourceType, Replacement string }
	}
}

func (w *flowWork) changeSetName() string { return "drydock-" + w.Run[:12] }
func (c *cloudChangeSet) empty() bool {
	return c.Status == "FAILED" && (strings.Contains(c.StatusReason, "didn't contain changes") || strings.Contains(c.StatusReason, "No updates are to be performed"))
}
func (w *flowWork) readChangeSet(ctx context.Context, call awsCall, stack, name string) (*cloudChangeSet, error) {
	for n := 0; ; n++ {
		out, err := call(ctx, "", []string{"cloudformation", "describe-change-set", "--stack-name", stack, "--change-set-name", name}, nil)
		if err != nil {
			return nil, err
		}
		var c cloudChangeSet
		if json.Unmarshal(out, &c) != nil {
			return nil, errors.New("AWS returned an unexpected change preview.")
		}
		if !strings.HasSuffix(c.Status, "_PENDING") && !strings.HasSuffix(c.Status, "_IN_PROGRESS") || n > 100 {
			return &c, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *flowWork) cloudPlan(ctx context.Context, call awsCall) flowOutcome {
	stack, err := readStack(ctx, call, w.shipName())
	if err != nil {
		return flowBlocked(err.Error())
	}
	kind, clean := "UPDATE", false
	switch {
	case stack == nil || stack.StackStatus == "REVIEW_IN_PROGRESS":
		kind = "CREATE"
	case stack.StackStatus == "ROLLBACK_COMPLETE" || stack.StackStatus == "ROLLBACK_FAILED" || stack.StackStatus == "CREATE_FAILED":
		kind, clean = "CREATE", true
	case strings.HasSuffix(stack.StackStatus, "_IN_PROGRESS") && !cloudHealthy(stack.StackStatus):
		return flowBlocked("AWS is still working on this stack (" + stack.StackStatus + "). Wait for it to finish, then try again.")
	case stack.StackStatus == "UPDATE_ROLLBACK_FAILED" || stack.StackStatus == "DELETE_FAILED":
		return flowBlocked("The stack " + w.shipName() + " is stuck in " + stack.StackStatus + ". Open it in the CloudFormation console and choose Continue update rollback or Delete, then try again.")
	}
	held := w.project.server.secrets.values(w.ID, w.Config.Environment)
	names := []string{}
	if w.Recipe.Origin == "generated" {
		names = w.cloudSecretNames()
	}
	if w.ticket == nil && (len(names) > 0 || clean) {
		detail := "Compare this version with " + w.cloudWhere() + " and list every change. Your application is not touched."
		if len(names) > 0 {
			detail += "\nSave " + strings.Join(names, ", ") + " in AWS Secrets Manager as " + w.cloudSecretID() + ". AWS charges a small monthly fee per secret."
		}
		if clean {
			detail += "\nRemove the empty stack that a failed first release left behind."
		}
		return flowApproval("Preview the changes", detail, flowTicket{binding: w.Image}, time.Now().Add(15*time.Minute))
	}
	if w.ticket != nil && w.ticket.binding != w.Image {
		return flowBlocked(errChanged.Error())
	}
	if clean {
		if _, err := call(ctx, "", []string{"cloudformation", "delete-stack", "--stack-name", stack.StackId}, nil); err != nil {
			return flowBlocked(err.Error())
		}
		for n := 0; n < 60; n++ {
			if s, err := readStack(ctx, call, w.shipName()); err == nil && s == nil || ctx.Err() != nil {
				break
			}
			time.Sleep(3 * time.Second)
		}
	}
	params := []flowMap{}
	if len(names) > 0 {
		version, err := w.cloudSaveSecrets(ctx, call, names, held)
		if err != nil {
			return flowBlocked(err.Error())
		}
		params = append(params, flowMap{"ParameterKey": "SecretVersion", "ParameterValue": version})
	} else {
		packaged, _ := readFlow(w.project.dir, "runs/"+w.Run+"/aws-template.json", 1<<20)
		declared := templateParameters(packaged)
		for _, name := range slices.Sorted(slices.Values(w.SecretNames)) {
			if !slices.Contains(declared, name) {
				continue
			}
			if v, ok := held[name]; ok {
				params = append(params, flowMap{"ParameterKey": name, "ParameterValue": v})
			} else if stack != nil && kind == "UPDATE" {
				params = append(params, flowMap{"ParameterKey": name, "UsePreviousValue": true})
			} else {
				return flowBlocked("Enter " + name + " again in Secret values. It is not kept when Drydock closes.")
			}
		}
		for _, name := range sortedKeys(w.Config.Env) {
			if slices.Contains(declared, name) {
				params = append(params, flowMap{"ParameterKey": name, "ParameterValue": w.Config.Env[name]})
			}
		}
	}
	w.log("command", "aws", "aws cloudformation create-change-set --stack-name "+w.shipName()+" --change-set-type "+kind)
	c, err := w.cloudChange(ctx, call, w.changeSetName(), kind, w.Image, params)
	if err != nil {
		return flowBlocked("AWS could not prepare the change preview. " + err.Error())
	}
	if c.empty() {
		return flowDone("Nothing to change. AWS already runs this version.")
	}
	if c.Status != "CREATE_COMPLETE" {
		return flowBlocked("AWS could not prepare the change preview. " + flowClip(safeFlowText(c.StatusReason), 500))
	}
	return flowDone("AWS listed " + cloudCount(c) + ". Nothing has changed yet.")
}
func templateParameters(packaged []byte) []string {
	var doc struct{ Parameters map[string]any }
	_ = json.Unmarshal(packaged, &doc)
	return sortedKeys(doc.Parameters)
}
func (w *flowWork) cloudChange(ctx context.Context, call awsCall, name, kind, image string, params []flowMap) (*cloudChangeSet, error) {
	in := flowMap{"StackName": w.shipName(), "ChangeSetName": name, "ChangeSetType": kind, "TemplateURL": w.cloudTemplateURL(image), "Parameters": params,
		"Capabilities": []string{"CAPABILITY_IAM", "CAPABILITY_NAMED_IAM", "CAPABILITY_AUTO_EXPAND"},
		"Tags":         []flowMap{{"Key": "drydock:app", "Value": w.App}, {"Key": "drydock:environment", "Value": w.Config.Environment}, {"Key": "drydock:revision", "Value": w.Revision[:12]}}}
	if kind == "CREATE" {
		in["OnStackFailure"] = "DELETE"
	}
	if _, err := call(ctx, "", []string{"cloudformation", "create-change-set"}, in); err != nil && awsCodeOf(err) != "AlreadyExistsException" {
		return nil, err
	}
	return w.readChangeSet(ctx, call, w.shipName(), name)
}
func cloudCount(c *cloudChangeSet) string {
	n := map[string]int{}
	for _, x := range c.Changes {
		n[x.ResourceChange.Action]++
	}
	parts := []string{}
	for _, a := range [][2]string{{"Add", "to add"}, {"Modify", "to change"}, {"Remove", "to remove"}, {"Import", "to import"}, {"Dynamic", "to decide while it runs"}} {
		if n[a[0]] > 0 {
			parts = append(parts, strconv.Itoa(n[a[0]])+" "+a[1])
		}
	}
	return firstOf(strings.Join(parts, ", "), "no resource changes")
}

// cloudSaveSecrets writes one versioned secret for the environment. Values
// that are no longer in memory are carried over inside this process only.
func (w *flowWork) cloudSaveSecrets(ctx context.Context, call awsCall, names []string, held map[string]string) (string, error) {
	id := w.cloudSecretID()
	var old struct{ SecretString, VersionId string }
	current := map[string]string{}
	out, err := call(ctx, "", []string{"secretsmanager", "get-secret-value", "--secret-id", id}, nil)
	exists := err == nil
	if err != nil && awsCodeOf(err) != "ResourceNotFoundException" {
		return "", err
	}
	if exists {
		_ = json.Unmarshal(out, &old)
		_ = json.Unmarshal([]byte(old.SecretString), &current)
	}
	next, missing := map[string]string{}, []string{}
	for _, n := range names {
		if v, ok := held[n]; ok {
			next[n] = v
		} else if v, ok := current[n]; ok {
			next[n] = v
		} else {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return "", errors.New("Add values for " + strings.Join(missing, ", ") + " in Secret values, then continue.")
	}
	body, _ := json.Marshal(next)
	if exists && fmt.Sprint(next) == fmt.Sprint(current) {
		return old.VersionId, nil
	}
	w.log("command", "aws", "aws secretsmanager put-secret-value --secret-id "+id+"  (values not shown)")
	if exists {
		out, err = call(ctx, "", []string{"secretsmanager", "put-secret-value"}, flowMap{"SecretId": id, "SecretString": string(body)})
	} else {
		out, err = call(ctx, "", []string{"secretsmanager", "create-secret"}, flowMap{"Name": id, "SecretString": string(body), "Tags": []flowMap{{"Key": "drydock:app", "Value": w.App}}})
	}
	if err != nil {
		return "", err
	}
	if json.Unmarshal(out, &old) != nil || old.VersionId == "" {
		return "", errors.New("AWS did not confirm the saved values.")
	}
	return old.VersionId, nil
}

// cloudRisks reads the exact template that will run and names what a careful
// reviewer would look for.
func cloudRisks(packaged []byte) []string {
	var doc struct {
		Resources map[string]struct {
			Type       string
			Properties map[string]any
		}
	}
	if json.Unmarshal(packaged, &doc) != nil {
		return nil
	}
	out := []string{}
	var wide func(v any) bool
	wide = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			if fmt.Sprint(x["Effect"]) == "Allow" {
				for _, key := range []string{"Action", "NotAction"} {
					list, ok := x[key].([]any)
					if !ok {
						list = []any{x[key]}
					}
					for _, a := range list {
						if s, _ := a.(string); s == "*" || strings.HasSuffix(s, ":*") || key == "NotAction" && s != "" {
							return true
						}
					}
				}
			}
			for _, y := range x {
				if wide(y) {
					return true
				}
			}
		case []any:
			for _, y := range x {
				if wide(y) {
					return true
				}
			}
		case string:
			return strings.HasSuffix(x, "/AdministratorAccess") || strings.HasSuffix(x, "/PowerUserAccess")
		}
		return false
	}
	for _, name := range sortedKeys(doc.Resources) {
		r := doc.Resources[name]
		text := string(prettyFlow(r.Properties))
		switch {
		case (strings.HasPrefix(r.Type, "AWS::IAM::") || r.Type == "AWS::Serverless::Function") && wide(r.Properties):
			out = append(out, "Check this: "+name+" gets broad permissions, such as every action of a service.")
		case r.Type == "AWS::Lambda::Url" && strings.Contains(text, `"AuthType": "NONE"`), strings.Contains(text, `"FunctionUrlConfig"`) && strings.Contains(text, `"NONE"`):
			out = append(out, "Anyone on the internet can call the function URL. Your app must check who is asking.")
		case strings.HasPrefix(r.Type, "AWS::EC2::SecurityGroup") && strings.Contains(text, `"0.0.0.0/0"`):
			out = append(out, "Check this: "+name+" accepts connections from the whole internet.")
		case strings.HasPrefix(r.Type, "AWS::RDS::") && strings.Contains(text, `"PubliclyAccessible": true`):
			out = append(out, "Check this: the database "+name+" is reachable from the internet.")
		}
	}
	return out
}

// ---- release ----

func (w *flowWork) cloudRelease(ctx context.Context, call awsCall) flowOutcome {
	c, err := w.readChangeSet(ctx, call, w.shipName(), w.changeSetName())
	if err != nil {
		if code := awsCodeOf(err); code == "ChangeSetNotFound" || code == "ChangeSetNotFoundException" || strings.Contains(err.Error(), "does not exist") {
			return flowBlocked("The change preview is gone. Start a new attempt to create a current one.")
		}
		return flowBlocked(err.Error())
	}
	packaged, err := readFlow(w.project.dir, "runs/"+w.Run+"/aws-template.json", 1<<20)
	if err != nil || "sha256:"+digestString(string(packaged)) != w.Image {
		return flowBlocked(errChanged.Error())
	}
	if c.empty() {
		stack, err := readStack(ctx, call, w.shipName())
		if err != nil || stack == nil {
			return flowBlocked("AWS reported no changes, but the stack could not be read. Try again.")
		}
		return w.cloudCheck(ctx, call, stack, packaged, "AWS already runs this version.", false)
	}
	if w.ticket == nil {
		if c.ExecutionStatus != "AVAILABLE" {
			return flowBlocked("The change preview can no longer be used (" + firstOf(c.ExecutionStatus, c.Status) + "). Start a new attempt.")
		}
		detail := w.Config.Environment + " · " + w.shipName() + " in " + w.cloudWhere() + "\nRevision " + w.Revision[:12] + " · " + cloudCount(c)
		shown := 0
		for _, x := range c.Changes {
			r := x.ResourceChange
			line := map[string]string{"Add": "Add ", "Modify": "Change ", "Remove": "Remove "}[r.Action]
			if line == "" {
				line = r.Action + " "
			}
			line += r.LogicalResourceId + " · " + strings.TrimPrefix(r.ResourceType, "AWS::")
			if r.Action == "Modify" && r.Replacement == "True" {
				line = "Replace " + r.LogicalResourceId + " · " + strings.TrimPrefix(r.ResourceType, "AWS::") + ". The old one is deleted, with anything stored in it."
			} else if shown >= 18 && r.Action == "Add" {
				continue
			}
			shown++
			detail += "\n" + line
		}
		if hidden := len(c.Changes) - shown; hidden > 0 {
			detail += fmt.Sprintf("\nand %d more to add", hidden)
		}
		for _, risk := range cloudRisks(packaged) {
			detail += "\n" + risk
		}
		if w.Recipe.Origin == "generated" && w.Config.Expose != "public" {
			detail += "\nPrivate: only requests signed with your AWS account can reach it. To open it to everyone, change Who can open it in Settings."
		}
		detail += "\nIf a resource fails, CloudFormation undoes the whole change. AWS bills this account for what these resources use."
		return flowApproval("Release to "+w.Config.Environment, detail, flowTicket{binding: c.ChangeSetId}, time.Now().Add(15*time.Minute))
	}
	if w.ticket.binding != c.ChangeSetId || c.ExecutionStatus != "AVAILABLE" {
		return flowBlocked("The change preview changed after you approved it. Start a new attempt.")
	}
	token := "drydock-" + w.Run
	l := w.shipLogger("aws")
	w.log("command", "aws", "aws cloudformation execute-change-set --stack-name "+w.shipName()+" --change-set-name "+w.changeSetName())
	if _, err := call(ctx, "", []string{"cloudformation", "execute-change-set"}, flowMap{"ChangeSetName": c.ChangeSetId, "ClientRequestToken": token}); err != nil {
		l.close("release")
		return flowBlocked("AWS did not start the release. " + err.Error())
	}
	status, stack, why, err := w.cloudWait(ctx, call, c.StackId, token, l.line)
	l.close("release")
	if err != nil && status == "" && why == "" {
		return flowUnknown("The connection to AWS was lost while the release was running. CloudFormation finishes or undoes it on its own. Check the result in a minute.")
	}
	if !cloudHealthy(status) {
		w.shipFailure(l)
		reason := firstOf(why, "CloudFormation reported "+status+".")
		if strings.HasPrefix(status, "UPDATE_ROLLBACK") {
			return flowOutcome{state: "restored", detail: "The release failed and AWS restored the previous version. " + reason}
		}
		return flowOutcome{state: "failed", detail: "The release failed and AWS removed what it had created. " + reason}
	}
	return w.cloudCheck(ctx, call, stack, packaged, "Released to "+w.Config.Environment+".", true)
}

func (w *flowWork) cloudCheck(ctx context.Context, call awsCall, stack *cloudStack, packaged []byte, done string, fresh bool) flowOutcome {
	rel := &flowRelease{Kind: w.Recipe.Kind, Image: w.Image, Run: w.Run, Revision: w.Revision, Environment: w.Config.Environment, Target: flowProfileName(w.Target), Health: w.Recipe.Health, At: time.Now().UTC(), Digest: w.Digest}
	rel.Watch = stack.output("AlertTopic") != ""
	if old := w.Release; old != nil {
		rel.Previous = old.Previous
		if old.Image != w.Image {
			rel.Previous = old.Image
		}
	}
	url := stack.url()
	private := w.Recipe.Origin == "generated" && w.Config.Expose != "public"
	fn := stack.output("FunctionName")
	if fn == "" && private {
		if names := w.cloudFunctions(ctx, call); len(names) > 0 {
			fn = names[0]
		}
	}
	rel.Address = firstOf(url, "stack "+w.shipName())
	if private && fn != "" {
		rel.Address = "private function " + fn
		if _, err := call(ctx, "", []string{"lambda", "invoke", "--function-name", fn, "--invocation-type", "DryRun", "/dev/null"}, nil); err != nil {
			return flowOutcome{state: "verified", release: rel, detail: done + " AWS accepted the stack, but this role could not test the function: " + err.Error()}
		}
		return flowOutcome{state: "verified", release: rel, detail: done + " The function is active and private to your AWS account."}
	}
	if url == "" {
		return flowOutcome{state: "verified", release: rel, detail: done + " Every resource in the stack is ready."}
	}
	code := cloudProbe(ctx, strings.TrimSuffix(url, "/")+firstOf(w.Recipe.Health, "/"))
	if code > 0 && code < 500 {
		return flowOutcome{state: "verified", release: rel, detail: fmt.Sprintf("%s HTTP %d from %s", done, code, url)}
	}
	answer := "did not answer"
	if code > 0 {
		answer = "returned HTTP " + strconv.Itoa(code)
	}
	if fresh && rel.Previous != "" && w.Recipe.Origin == "generated" {
		w.log("command", "aws", "aws cloudformation execute-change-set  (previous version)")
		if err := w.cloudRestore(ctx, call, rel.Previous); err == nil {
			return flowOutcome{state: "restored", detail: "The new version " + answer + ", so Drydock put the previous version back. Read the function's log for the cause."}
		}
	}
	return flowOutcome{state: "failed", release: rel, detail: "AWS finished the release, but " + url + " " + answer + ". Open Health and logs to see why."}
}
func cloudProbe(ctx context.Context, url string) int {
	client := http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	code := 0
	for n := 0; n < 6; n++ {
		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return 0
		}
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			if code = resp.StatusCode; code < 500 && code != 403 {
				return code
			}
		}
		select {
		case <-ctx.Done():
			return code
		case <-time.After(5 * time.Second):
		}
	}
	return code
}

// cloudRestore applies an earlier packaged template again.
func (w *flowWork) cloudRestore(ctx context.Context, call awsCall, image string) error {
	if !agentBatchImageID.MatchString(image) {
		return errors.New("There is no earlier version to go back to.")
	}
	out, err := os.CreateTemp("", "drydock-aws-template-*")
	if err != nil {
		return err
	}
	out.Close()
	defer os.Remove(out.Name())
	if _, err := call(ctx, "", []string{"s3api", "get-object", "--bucket", w.cloudBucket(), "--key", w.cloudTemplateKey(image), "--expected-bucket-owner", w.Target.Account, out.Name()}, nil); err != nil {
		return errors.New("The earlier package is no longer in the bucket. Release that revision again instead.")
	}
	packaged, _ := os.ReadFile(out.Name())
	if "sha256:"+digestString(string(packaged)) != image {
		return errors.New("The earlier package does not match its record.")
	}
	params := []flowMap{}
	stack, err := readStack(ctx, call, w.shipName())
	if err != nil || stack == nil {
		return errors.New("The stack could not be read.")
	}
	declared := templateParameters(packaged)
	for _, p := range stack.Parameters {
		if slices.Contains(declared, p.ParameterKey) {
			params = append(params, flowMap{"ParameterKey": p.ParameterKey, "UsePreviousValue": true})
		}
	}
	c, err := w.cloudChange(ctx, call, "drydock-back-"+flowID()[:12], "UPDATE", image, params)
	if err != nil {
		return err
	}
	if c.empty() {
		return nil
	}
	if c.ExecutionStatus != "AVAILABLE" {
		return errors.New(firstOf(flowClip(safeFlowText(c.StatusReason), 300), "AWS could not prepare the earlier version."))
	}
	token := "drydock-" + flowID()
	if _, err := call(ctx, "", []string{"cloudformation", "execute-change-set"}, flowMap{"ChangeSetName": c.ChangeSetId, "ClientRequestToken": token}); err != nil {
		return err
	}
	status, _, why, err := w.cloudWait(ctx, call, c.StackId, token, nil)
	if err != nil {
		return err
	}
	if !cloudHealthy(status) {
		return errors.New("AWS could not go back to the earlier version. " + firstOf(why, status))
	}
	return nil
}

// ---- the running stack ----

func (r *flowRelease) cloud() bool { return r != nil && (r.Kind == "function" || r.Kind == "stack") }

func (w *flowWork) cloudFunctions(ctx context.Context, call awsCall) []string {
	out, err := call(ctx, "", []string{"cloudformation", "describe-stack-resources", "--stack-name", w.shipName()}, nil)
	var v struct {
		StackResources []struct{ ResourceType, PhysicalResourceId string }
	}
	names := []string{}
	if err == nil && json.Unmarshal(out, &v) == nil {
		for _, r := range v.StackResources {
			if r.ResourceType == "AWS::Lambda::Function" && len(names) < 4 {
				names = append(names, r.PhysicalResourceId)
			}
		}
	}
	return names
}
func (w *flowWork) cloudStatus(ctx context.Context, rel *flowRelease) (*serviceView, error) {
	call, err := w.sameAccount(ctx)
	if err != nil {
		return nil, err
	}
	v := &serviceView{Name: w.shipName(), Release: rel, CheckedAt: time.Now().UTC(), Command: "aws cloudformation describe-stacks --stack-name " + w.shipName(), HasPrevious: rel.Previous != "", Watch: rel.Watch, State: "missing"}
	stack, err := readStack(ctx, call, w.shipName())
	if err != nil || stack == nil {
		return v, err
	}
	v.Facts = append(v.Facts, [2]string{"Stack", strings.ToLower(strings.ReplaceAll(stack.StackStatus, "_", " "))})
	v.State = "stopped"
	if strings.HasSuffix(stack.StackStatus, "_COMPLETE") && stack.StackStatus != "ROLLBACK_COMPLETE" || cloudHealthy(stack.StackStatus) {
		v.State, v.Healthy = "running", true
	}
	if strings.HasPrefix(rel.Address, "https://") {
		probe, cancel := context.WithTimeout(ctx, 12*time.Second)
		code := cloudProbe(probe, strings.TrimSuffix(rel.Address, "/")+firstOf(rel.Health, "/"))
		cancel()
		if code > 0 {
			v.Code = strconv.Itoa(code)
		}
		v.Healthy = v.Healthy && code > 0 && code < 500
	}
	now := time.Now().UTC()
	totals := map[string]float64{}
	for _, fn := range w.cloudFunctions(ctx, call) {
		for _, metric := range []string{"Invocations", "Errors"} {
			out, err := call(ctx, "", []string{"cloudwatch", "get-metric-statistics", "--namespace", "AWS/Lambda", "--metric-name", metric, "--dimensions", "Name=FunctionName,Value=" + fn, "--start-time", now.Add(-24 * time.Hour).Format(time.RFC3339), "--end-time", now.Format(time.RFC3339), "--period", "86400", "--statistics", "Sum"}, nil)
			var m struct{ Datapoints []struct{ Sum float64 } }
			if err == nil && json.Unmarshal(out, &m) == nil {
				totals[metric] += 0
				for _, d := range m.Datapoints {
					totals[metric] += d.Sum
				}
			}
		}
	}
	if _, ok := totals["Invocations"]; ok {
		v.Facts = append(v.Facts, [2]string{"Requests, last 24 hours", strconv.FormatFloat(totals["Invocations"], 'f', 0, 64)}, [2]string{"Errors, last 24 hours", strconv.FormatFloat(totals["Errors"], 'f', 0, 64)})
	}
	return v, nil
}
func (w *flowWork) cloudLogs(ctx context.Context, rel *flowRelease) (*serviceView, error) {
	call, err := w.sameAccount(ctx)
	if err != nil {
		return nil, err
	}
	stack, err := readStack(ctx, call, w.shipName())
	if err != nil || stack == nil {
		return nil, firstError(err, errors.New("The stack is no longer in this account."))
	}
	groups := []string{}
	if g := stack.output("LogGroup"); g != "" {
		groups = append(groups, g)
	} else {
		for _, fn := range w.cloudFunctions(ctx, call) {
			groups = append(groups, "/aws/lambda/"+fn)
		}
	}
	v := &serviceView{Name: w.shipName(), Release: rel, CheckedAt: time.Now().UTC(), Command: "aws logs filter-log-events"}
	var lines []string
	since := strconv.FormatInt(time.Now().Add(-6*time.Hour).UnixMilli(), 10)
	for _, g := range groups {
		out, err := call(ctx, "", []string{"logs", "filter-log-events", "--log-group-name", g, "--start-time", since, "--max-items", "200"}, nil)
		if err != nil {
			if awsCodeOf(err) == "ResourceNotFoundException" {
				continue
			}
			return nil, err
		}
		var m struct {
			Events []struct {
				Timestamp int64
				Message   string
			}
		}
		_ = json.Unmarshal(out, &m)
		for _, e := range m.Events {
			text := cleanTerminalLine(strings.TrimSpace(e.Message))
			if text == "" {
				continue
			}
			if sensitiveFlow(text) {
				text = "[Sensitive output omitted]"
			}
			lines = append(lines, time.UnixMilli(e.Timestamp).UTC().Format("2006-01-02T15:04:05.000Z")+" "+flowClip(text, 600))
		}
	}
	v.Log = strings.Join(lines, "\n")
	if v.Log == "" {
		v.Detail = "No log entries in the last 6 hours. A function writes one when it is called."
	}
	return v, nil
}
func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

var cloudEmail = regexp.MustCompile(`^[^\s@"'<>]{1,64}@[A-Za-z0-9.-]{3,190}$`)

// cloudService runs one confirmed change against the stack.
func (w *flowWork) cloudService(ctx context.Context, in flowInput) (string, error) {
	call, err := w.sameAccount(ctx)
	if err != nil {
		return "", err
	}
	p := w.project
	p.Lock()
	rel := *p.Release
	p.Unlock()
	switch in.Kind {
	case "rollback":
		if rel.Previous == "" {
			return "", errors.New("There is no earlier version to go back to.")
		}
		w.log("command", "aws", "aws cloudformation execute-change-set  (previous version)")
		if err := w.cloudRestore(ctx, call, rel.Previous); err != nil {
			return "", err
		}
		p.Lock()
		p.Release.Image, p.Release.Previous, p.Release.Revision, p.Release.At = rel.Previous, rel.Image, "", time.Now().UTC()
		p.Unlock()
		return "Rolled back to the previous version.", nil
	case "remove":
		w.log("command", "aws", "aws cloudformation delete-stack --stack-name "+w.shipName())
		stack, err := readStack(ctx, call, w.shipName())
		if err != nil {
			return "", err
		}
		if stack != nil {
			if _, err := call(ctx, "", []string{"cloudformation", "delete-stack", "--stack-name", stack.StackId}, nil); err != nil {
				return "", err
			}
			status, _, why, err := w.cloudWait(ctx, call, stack.StackId, "", nil)
			if err == nil && status != "DELETE_COMPLETE" {
				return "", errors.New("AWS could not delete everything. " + firstOf(why, status))
			}
		}
		_, _ = call(ctx, "", []string{"secretsmanager", "delete-secret", "--secret-id", w.cloudSecretID(), "--recovery-window-in-days", "7"}, nil)
		p.Lock()
		p.Release = nil
		if p.statusOf("release") != "" {
			p.step("release", "planned", "The stack was deleted.")
			p.Status = "planning"
		}
		p.Unlock()
		return "Deleted the stack. Its secret values can be restored for 7 days.", nil
	case "subscribe":
		if !cloudEmail.MatchString(in.Message) {
			return "", errors.New("Enter one email address.")
		}
		stack, err := readStack(ctx, call, w.shipName())
		if err != nil || stack == nil {
			return "", firstError(err, errNoRelease)
		}
		topic := stack.output("AlertTopic")
		if topic == "" {
			return "", errors.New("Turn on Monitoring in Settings and release again first. That adds the alarm.")
		}
		if _, err := call(ctx, "", []string{"sns", "subscribe"}, flowMap{"TopicArn": topic, "Protocol": "email", "Endpoint": in.Message}); err != nil {
			return "", err
		}
		return "AWS sent a confirmation email. Alerts start after you confirm it.", nil
	}
	return "", errors.New("AWS manages this app, so it can't be started or stopped here.")
}

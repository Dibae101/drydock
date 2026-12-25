package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func windowsPowerShell(ctx context.Context, script string) *exec.Cmd {
	root := os.Getenv("SystemRoot")
	if !filepath.IsAbs(root) {
		root = `C:\Windows`
	}
	return exec.CommandContext(ctx, filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
}

func windowsLocalTarget(ctx context.Context, s *targetCheck) error {
	b, err := windowsPowerShell(ctx, `$ErrorActionPreference = 'Stop'
 $os = Get-CimInstance Win32_OperatingSystem
 $drive = Get-PSDrive -Name (Get-Location).Drive.Name
 @{ ram = [int64]$os.TotalVisibleMemorySize * 1024; disk = [int64]$drive.Free } | ConvertTo-Json -Compress`).Output()
	if err != nil {
		return err
	}
	var capacity struct{ Ram, Disk int64 }
	if err = json.Unmarshal(b, &capacity); err != nil || capacity.Ram <= 0 || capacity.Disk < 0 {
		return fmt.Errorf("invalid Windows capacity result")
	}
	s.OS, s.Architecture, s.CPU, s.RAMGiB, s.DiskGiB = "Windows", runtime.GOARCH, runtime.NumCPU(), float64(capacity.Ram)/(1<<30), float64(capacity.Disk)/(1<<30)
	s.Tools = map[string]bool{}
	for _, name := range []string{"docker", "python3", "java", "node", "go", "Rscript", "cc", "c++", "make", "cmake", "cargo", "dotnet", "ruby", "php", "git"} {
		if _, err := exec.LookPath(name); err == nil {
			s.Tools[name] = true
		}
	}
	s.Reachable = true
	return nil
}

var windowsTerminalScripts = map[string]string{
	"system":            `Get-CimInstance Win32_OperatingSystem | Select-Object Caption,Version,OSArchitecture | Format-List`,
	"disk":              `Get-PSDrive -Name (Get-Location).Drive.Name | Select-Object Name,Used,Free | Format-List`,
	"uptime":            `$os=Get-CimInstance Win32_OperatingSystem; "Up for " + ((Get-Date)-$os.LastBootUpTime).ToString()`,
	"runtimes":          `foreach($tool in 'docker','python3','node','go','java','git','dotnet','Rscript','cc','make'){if(Get-Command $tool -CommandType Application -ErrorAction SilentlyContinue){"${tool}: found"}else{"${tool}: not found"}}`,
	"docker-containers": `docker ps --format '{{.ID}} {{.Status}}'`,
	"docker-images":     `docker image ls --format '{{.ID}} {{.Size}}'`,
	"docker-version":    `$tool=Get-Command docker -CommandType Application -ErrorAction SilentlyContinue; if($tool){ & $tool.Source --version; & $tool.Source compose version }else{'Docker CLI not found.'}`,
	"jenkins-service":   `$svc=Get-Service Jenkins -ErrorAction SilentlyContinue; if($svc -and $svc.Status -eq "Running"){"Jenkins system service: active"}else{"Jenkins system service: not verified"}`,
	"docker-service":    `$svc=Get-Service 'com.docker.service' -ErrorAction SilentlyContinue; if($svc){$svc.Status.ToString()}else{'Docker Desktop service not found.'}`,
}

func windowsTerminalCommand(ctx context.Context, shellScript string) (*exec.Cmd, error) {
	for _, item := range targetCommands {
		if shellScript == item.script {
			if script, ok := windowsTerminalScripts[item.ID]; ok {
				return windowsPowerShell(ctx, `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.Encoding]::UTF8; `+script), nil
			}
		}
	}
	// Optional integration discovery supplies only names from the fixed tool catalog.
	for _, item := range integrations {
		if item.executable != "" && item.executable == strings.TrimSpace(item.executable) &&
			shellScript == fmt.Sprintf("if command -v '%s' >/dev/null 2>&1; then printf 'found\\n'; else printf 'missing\\n'; fi", item.executable) {
			if _, err := exec.LookPath(item.executable); err != nil {
				return windowsPowerShell(ctx, "'missing'"), nil
			}
			return windowsPowerShell(ctx, "'found'"), nil
		}
	}
	return nil, fmt.Errorf("unrecognized Windows read-only check")
}

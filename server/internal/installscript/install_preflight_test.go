package installscript

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"backupx/server/internal/model"
)

// Git Bash 启动时可能自动补充系统路径。进入 shell 后再次限定命令查找范围，
// 避免 wget 分支意外命中宿主机的 curl，并确保只调用测试提供的模拟命令。
const isolatedPath = "PATH=\"$PWD\"\n"

// 仅在隔离目录中执行模板，不接触宿主机服务与容器。
func runInstallerFailure(t *testing.T, ctx Context, fixtures string) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX sh unavailable")
	}
	grep, err := exec.LookPath("grep")
	if err != nil {
		t.Skip("grep unavailable")
	}
	script, err := RenderScript(ctx)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cfg := filepath.Join(root, "etc", "backupx-agent")
	if err := os.MkdirAll(cfg, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"agent.token", "config.yaml", "ca.pem"} {
		if err := os.WriteFile(filepath.Join(cfg, file), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	script = strings.NewReplacer("/etc/", root+"/etc/", "/opt/", root+"/opt/", "/var/lib/", root+"/var/lib/").Replace(script)
	prefix := `
id() { echo 0; }
grep() { "$GREP" "$@"; }
install() { echo 'unexpected installation' >&2; exit 80; }
curl() { echo 'unexpected network request' >&2; exit 81; }
systemctl() { echo 'unexpected service operation' >&2; exit 82; }
`
	cmd := exec.Command(sh, "-s")
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + root, "GREP=" + grep, "TMPDIR=" + root}
	cmd.Stdin = strings.NewReader(isolatedPath + prefix + "\n" + fixtures + "\n" + script)
	output, err := cmd.CombinedOutput()
	var failure *exec.ExitError
	if !errors.As(err, &failure) || failure.ExitCode() == 0 || strings.Contains(string(output), "unexpected") || strings.Contains(string(output), ctx.AgentToken) {
		t.Fatalf("installer did not stop safely: %v", err)
	}
	for _, file := range []string{"agent.token", "config.yaml", "ca.pem"} {
		if contents, err := os.ReadFile(filepath.Join(cfg, file)); err != nil || string(contents) != "original" {
			t.Fatalf("installer changed %s: %v", file, err)
		}
	}
	return string(output)
}

func TestDockerInstallProtectsExistingContainersAndConfig(t *testing.T) {
	ctx := testCtx
	ctx.Mode, ctx.Arch = model.InstallModeDocker, model.InstallArchAmd64
	for _, tc := range []struct{ name, list, want string }{
		{"collision", `printf '%s\n' other backupx-agent`, "已保留原容器"},
		{"daemon unavailable", "return 1", "无法检查已有容器"},
		{"pull failed", "echo backupx-agent-other", "fixture pull failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := runInstallerFailure(t, ctx, `
docker() {
    case "$1" in
        ps) [ "$2 $3 $4" = '-a --format {{.Names}}' ] || exit 84; `+tc.list+` ;;
        pull) echo 'fixture pull failed' >&2; return 1 ;;
        *) echo 'unexpected docker mutation' >&2; exit 83 ;;
    esac
}`)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("missing result for %s", tc.name)
			}
		})
	}
	script, err := RenderScript(ctx)
	if err != nil || strings.Contains(script, "docker rm") {
		t.Fatalf("installer must not remove existing containers: %v", err)
	}
}

func TestBinaryInstallChecksBeforeConfigChanges(t *testing.T) {
	ctx := testCtx
	ctx.Arch = model.InstallArchAmd64
	for _, tc := range []struct{ name, fixture, result string }{
		{"download", `curl() { echo 'download interrupted' >&2; return 1; }`, "download interrupted"},
		{"missing checksum", `curl() { case "$*" in *.sha256*) return 1;; esac; }`, "无法下载 SHA-256 校验文件"},
		{"different archive", `curl() { printf '%064d  other.tar.gz\n' 0 > "$RELEASE_DIR/$ARCHIVE.sha256"; }`, "校验文件与当前安装包不匹配"},
		{"bad digest", `curl() { printf '%064dz  %s\n' 0 "$ARCHIVE" > "$RELEASE_DIR/$ARCHIVE.sha256"; }`, "校验文件与当前安装包不匹配"},
		{"digest", `curl() { printf '%064d  %s\n' 0 "$ARCHIVE" > "$RELEASE_DIR/$ARCHIVE.sha256"; }
sha256sum() { echo 'checksum mismatch' >&2; return 1; }`, "checksum mismatch"},
		{"archive", `curl() { printf '%064d  %s\n%064d  other\n' 0 "$ARCHIVE" 0 > "$RELEASE_DIR/$ARCHIVE.sha256"; }
sha256sum() {
    [ "$1 $2" = '-c -' ] && read -r hash name && [ "$name" = "$ARCHIVE" ] && ! read -r other
}
tar() { echo 'corrupt archive' >&2; return 1; }`, "corrupt archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := runInstallerFailure(t, ctx, `
mktemp() { printf '%s' "$TMPDIR"; }
rm() { echo 'fixture cleanup'; }
`+tc.fixture)
			if !strings.Contains(output, tc.result) || !strings.Contains(output, "fixture cleanup") {
				t.Fatalf("missing %s rejection or cleanup", tc.name)
			}
		})
	}
}

func TestInstallerMissingPrivateCAStopsBeforeDownload(t *testing.T) {
	ctx := testCtx
	ctx.Arch = model.InstallArchAmd64
	ctx.CACertFile = "/etc/not-provisioned.pem"
	output := runInstallerFailure(t, ctx, "")
	if !strings.Contains(output, "无法读取 CA 证书") {
		t.Fatal("missing CA not detected")
	}
}

func TestInstallerStatusPassesCredentialsOnlyViaStdin(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX sh unavailable")
	}
	grep, err := exec.LookPath("grep")
	if err != nil {
		t.Skip("grep unavailable")
	}
	for _, client := range []string{"curl", "wget"} {
		t.Run(client, func(t *testing.T) {
			ctx := testCtx
			if client == "curl" {
				ctx.ProxyURL = "socks5h://127.0.0.1:1080"
				ctx.CACertFile = "/etc/fixture.pem"
			}
			script, err := RenderScript(ctx)
			if err != nil {
				t.Fatal(err)
			}
			helpers, _, ok := strings.Cut(script, "# 1. 前置检查")
			if !ok {
				t.Fatal("missing template preflight")
			}
			root := t.TempDir()
			cmd := exec.Command(sh, "-s")
			cmd.Dir = root
			cmd.Env = []string{"PATH=" + root, "GREP=" + grep}
			cmd.Stdin = strings.NewReader(isolatedPath + helpers + `
grep() { "$GREP" "$@"; }
` + client + `() {
    case "$*" in *"$AGENT_TOKEN"*) return 1;; esac
    read -r line || return 1
    case "$1" in
        -q)
            [ "$line" = "X-Agent-Token: $AGENT_TOKEN" ] || return 1
            [ "$*" = "-q -fsS --max-time 5 --proxy $PROXY_URL --cacert $CA_CERT_FILE -H @- $MASTER_URL/api/v1/agent/self" ] || return 1
            ;;
        --config=/dev/stdin)
            [ "$line" = "header = X-Agent-Token: $AGENT_TOKEN" ] || return 1
            [ "$*" = "--config=/dev/stdin -q -T 5 --max-redirect=0 -O - $MASTER_URL/api/v1/agent/self" ] || return 1
            ;;
        *) return 1 ;;
    esac
    printf '%s' '{"status":"online"}'
}
agent_is_online
`)
			output, err := cmd.CombinedOutput()
			if err != nil || strings.Contains(string(output), ctx.AgentToken) {
				t.Fatalf("private status check failed: %v", err)
			}
		})
	}
}

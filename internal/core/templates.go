package core

import (
	"errors"
	"strconv"
	"strings"

	"github.com/zjb9151/svn-server-next/internal/model"
)

// Built-in templates use bash. They read context from the env vars injected by hook-runner
// and secrets from SECRET_* vars, never hard-coded.
var builtinTemplates = []model.HookTemplate{
	{Key: "commit-msg-check", Name: "提交信息校验", Category: "校验", HookTypes: "pre-commit", Interpreter: "bash",
		Description: "提交说明不得少于指定字符数（MIN_LEN 可修改）",
		Script: `#!/bin/bash
MIN_LEN=5
LOG=$("$SVN_BIN_DIR/svnlook" log -t "$SVN_TXN" "$SVN_REPO_PATH")
LEN=$(printf '%s' "$LOG" | tr -d '[:space:]' | wc -m)
if [ "$LEN" -lt "$MIN_LEN" ]; then
  echo "提交被拒绝：提交说明不能少于 ${MIN_LEN} 个字符，请填写有意义的提交说明。" >&2
  exit 1
fi
exit 0
`},
	{Key: "max-file-size", Name: "禁止大文件", Category: "校验", HookTypes: "pre-commit", Interpreter: "bash",
		Description: "禁止提交超过 MAX_MB 的单个文件",
		Script: `#!/bin/bash
MAX_MB=50
MAX=$((MAX_MB*1024*1024))
LOOK="$SVN_BIN_DIR/svnlook"
FAIL=0
while IFS= read -r line; do
  act="${line:0:1}"; path="${line:4}"
  [ "$act" = "D" ] && continue
  case "$path" in */) continue;; esac
  size=$("$LOOK" filesize -t "$SVN_TXN" "$SVN_REPO_PATH" "$path" 2>/dev/null || echo 0)
  if [ "$size" -gt "$MAX" ]; then
    echo "提交被拒绝：文件 $path 大小 $((size/1024/1024))MB，超过 ${MAX_MB}MB 限制。" >&2
    FAIL=1
  fi
done < <("$LOOK" changed -t "$SVN_TXN" "$SVN_REPO_PATH")
exit $FAIL
`},
	{Key: "sensitive-words", Name: "敏感词拦截", Category: "校验", HookTypes: "pre-commit", Interpreter: "bash",
		Description: "提交说明或新增内容包含敏感词时拒绝提交（WORDS 可修改）",
		Script: `#!/bin/bash
WORDS="password=|secret_key|私钥|BEGIN RSA PRIVATE KEY"
LOOK="$SVN_BIN_DIR/svnlook"
if "$LOOK" log -t "$SVN_TXN" "$SVN_REPO_PATH" | grep -Eiq "$WORDS"; then
  echo "提交被拒绝：提交说明包含敏感词。" >&2; exit 1
fi
if "$LOOK" diff -t "$SVN_TXN" "$SVN_REPO_PATH" | grep -E '^\+[^+]' | grep -Eiq "$WORDS"; then
  echo "提交被拒绝：提交内容包含敏感信息（如密码、私钥），请移除后再提交。" >&2; exit 1
fi
exit 0
`},
	{Key: "tag-freeze", Name: "Tag 冻结", Category: "校验", HookTypes: "pre-commit", Interpreter: "bash",
		Description: "tags 下的标签创建后即冻结：只允许新建标签，禁止修改、删除已有标签的内容",
		Script: `#!/bin/bash
LOOK="$SVN_BIN_DIR/svnlook"
CHANGES=$("$LOOK" changed -t "$SVN_TXN" "$SVN_REPO_PATH")
while IFS= read -r line; do
  [ -z "$line" ] && continue
  act="${line:0:1}"; path="${line:4}"
  # tag root = everything up to and including "tags/<name>/"
  tagroot=$(printf '%s' "$path" | sed -n -E 's#^((.*/)?tags/[^/]+/).*#\1#p')
  [ -z "$tagroot" ] && continue
  # allowed only when the tag itself is newly added in this commit
  if ! printf '%s\n' "$CHANGES" | grep -Fxq "A   $tagroot"; then
    echo "提交被拒绝：标签 $tagroot 已冻结，禁止修改或删除（$path）。" >&2
    exit 1
  fi
done <<< "$CHANGES"
exit 0
`},
	{Key: "wecom-notify", Name: "企业微信通知", Category: "通知", HookTypes: "post-commit", Interpreter: "bash", Secrets: "WECOM_WEBHOOK",
		Description: "提交后推送到企业微信群机器人，需配置密钥 WECOM_WEBHOOK",
		Script:      notifyScript(`{"msgtype":"text","text":{"content":"%s"}}`, "WECOM_WEBHOOK")},
	{Key: "dingtalk-notify", Name: "钉钉通知", Category: "通知", HookTypes: "post-commit", Interpreter: "bash", Secrets: "DINGTALK_WEBHOOK",
		Description: "提交后推送到钉钉群机器人，需配置密钥 DINGTALK_WEBHOOK（机器人安全设置建议使用关键词“SVN”）",
		Script:      notifyScript(`{"msgtype":"text","text":{"content":"%s"}}`, "DINGTALK_WEBHOOK")},
	{Key: "feishu-notify", Name: "飞书通知", Category: "通知", HookTypes: "post-commit", Interpreter: "bash", Secrets: "FEISHU_WEBHOOK",
		Description: "提交后推送到飞书群机器人，需配置密钥 FEISHU_WEBHOOK",
		Script:      notifyScript(`{"msg_type":"text","content":{"text":"%s"}}`, "FEISHU_WEBHOOK")},
	{Key: "webhook-push", Name: "Webhook 推送", Category: "通知", HookTypes: "post-commit", Interpreter: "bash", Secrets: "WEBHOOK_URL",
		Description: "提交后以 JSON 推送到自定义地址，需配置密钥 WEBHOOK_URL",
		Script: `#!/bin/bash
LOOK="$SVN_BIN_DIR/svnlook"
esc() { sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | awk '{printf "%s\\n", $0}'; }
MSG=$("$LOOK" log -r "$SVN_REV" "$SVN_REPO_PATH" | esc)
CHANGED=$("$LOOK" changed -r "$SVN_REV" "$SVN_REPO_PATH" | head -100 | esc)
BODY="{\"repo\":\"$SVN_REPO_NAME\",\"revision\":$SVN_REV,\"author\":\"$SVN_USER\",\"message\":\"$MSG\",\"changed\":\"$CHANGED\"}"
curl -sS -m 10 -H 'Content-Type: application/json' -d "$BODY" "$SECRET_WEBHOOK_URL"
`},
	{Key: "mirror-sync", Name: "镜像同步", Category: "同步", HookTypes: "post-commit,post-revprop-change", Interpreter: "bash", Secrets: "MIRROR_URL,MIRROR_USER,MIRROR_PASS",
		Description: "提交后通过 svnsync 同步到镜像仓库（镜像需预先 svnsync init），需配置密钥 MIRROR_URL/MIRROR_USER/MIRROR_PASS",
		Script: `#!/bin/bash
"$SVN_BIN_DIR/svnsync" sync --non-interactive \
  --sync-username "$SECRET_MIRROR_USER" --sync-password "$SECRET_MIRROR_PASS" \
  "$SECRET_MIRROR_URL" >/dev/null 2>&1 &
exit 0
`},
	{Key: "lock-notify", Name: "锁变更通知", Category: "通知", HookTypes: "post-lock,post-unlock", Interpreter: "bash", Secrets: "WEBHOOK_URL",
		Description: "加锁/解锁后推送 JSON 到 WEBHOOK_URL，锁定路径从标准输入读取",
		Script: `#!/bin/bash
PATHS=$(cat | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | awk '{printf "%s\\n", $0}')
BODY="{\"repo\":\"$SVN_REPO_NAME\",\"event\":\"$SVN_HOOK_TYPE\",\"user\":\"$SVN_USER\",\"paths\":\"$PATHS\"}"
curl -sS -m 10 -H 'Content-Type: application/json' -d "$BODY" "$SECRET_WEBHOOK_URL"
`},
	{Key: "lock-owner-only", Name: "仅允许锁拥有者解锁", Category: "校验", HookTypes: "pre-unlock", Interpreter: "bash",
		Description: "禁止非锁拥有者强制解锁（管理员可在 Web 页面强制解锁）",
		Script: `#!/bin/bash
OWNER=$("$SVN_BIN_DIR/svnlook" lock "$SVN_REPO_PATH" "$SVN_ARG_PATH" | sed -n 's/^Owner: //p')
if [ -n "$OWNER" ] && [ "$OWNER" != "$SVN_USER" ]; then
  echo "解锁被拒绝：文件 $SVN_ARG_PATH 由 $OWNER 锁定，只有锁拥有者可以解锁。" >&2
  exit 1
fi
exit 0
`},
	{Key: "revprop-log-only", Name: "仅允许修改提交日志", Category: "校验", HookTypes: "pre-revprop-change", Interpreter: "bash",
		Description: "只允许修改 svn:log，禁止修改作者、时间等其它版本属性",
		Script: `#!/bin/bash
if [ "$SVN_ARG_PROPNAME" = "svn:log" ] && [ "$SVN_ARG_ACTION" = "M" ]; then exit 0; fi
echo "禁止修改版本属性 $SVN_ARG_PROPNAME ，仅允许修改提交日志。" >&2
exit 1
`},
}

func notifyScript(jsonFmt, secretName string) string {
	return `#!/bin/bash
LOOK="$SVN_BIN_DIR/svnlook"
MSG=$("$LOOK" log -r "$SVN_REV" "$SVN_REPO_PATH")
FILES=$("$LOOK" changed -r "$SVN_REV" "$SVN_REPO_PATH" | head -20)
TEXT=$(printf 'SVN 提交通知\n仓库: %s\n版本: r%s\n作者: %s\n说明: %s\n变更:\n%s' "$SVN_REPO_NAME" "$SVN_REV" "$SVN_USER" "$MSG" "$FILES" \
  | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | awk '{printf "%s\\n", $0}')
BODY=$(printf '` + jsonFmt + `' "$TEXT")
curl -sS -m 10 -H 'Content-Type: application/json' -d "$BODY" "$SECRET_` + secretName + `"
exit 0
`
}

// SeedTemplates inserts or refreshes built-in templates (template sync on start).
func (a *App) SeedTemplates() error {
	for _, t := range builtinTemplates {
		t.Builtin = true
		var cur model.HookTemplate
		if err := a.DB.Where(&model.HookTemplate{Key: t.Key}).First(&cur).Error; err == nil {
			t.ID, t.CreatedAt = cur.ID, cur.CreatedAt
		}
		if err := a.DB.Save(&t).Error; err != nil {
			return err
		}
	}
	return nil
}

type TemplateInput struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	HookTypes   string `json:"hook_types"`
	Description string `json:"description"`
	Interpreter string `json:"interpreter"`
	Script      string `json:"script"`
	Secrets     string `json:"secrets"`
}

func (a *App) SaveTemplate(id uint, in TemplateInput, act Actor) (*model.HookTemplate, error) {
	var t model.HookTemplate
	if id > 0 {
		if err := a.DB.First(&t, id).Error; err != nil {
			return nil, ErrNotFound
		}
		if t.Builtin {
			return nil, errors.New("内置模板不可修改，可复制为新模板后编辑")
		}
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, errors.New("请填写模板名称")
	}
	if !validInterpreter(in.Interpreter) {
		return nil, errors.New("不支持的解释器")
	}
	for _, ht := range strings.Split(in.HookTypes, ",") {
		if _, ok := FindHookKind(strings.TrimSpace(ht)); !ok && strings.TrimSpace(ht) != "" {
			return nil, errors.New("钩子类型无效: " + ht)
		}
	}
	secrets, err := normalizeSecrets(in.Secrets)
	if err != nil {
		return nil, err
	}
	t.Name, t.Category, t.HookTypes, t.Description, t.Interpreter, t.Script, t.Secrets =
		in.Name, in.Category, in.HookTypes, in.Description, in.Interpreter, in.Script, secrets
	if id == 0 {
		t.Key = ""
	}
	if err := a.DB.Save(&t).Error; err != nil {
		return nil, err
	}
	if t.Key == "" {
		t.Key = "custom-" + strconv.FormatUint(uint64(t.ID), 10)
		a.DB.Model(&t).Updates(model.HookTemplate{Key: t.Key})
	}
	a.Audit(act, "template", "save", t.Name, "", true)
	return &t, nil
}

func (a *App) DeleteTemplate(id uint, act Actor) error {
	var t model.HookTemplate
	if err := a.DB.First(&t, id).Error; err != nil {
		return ErrNotFound
	}
	if t.Builtin {
		return errors.New("内置模板不可删除")
	}
	if err := a.DB.Delete(&t).Error; err != nil {
		return err
	}
	a.Audit(act, "template", "delete", t.Name, "", true)
	return nil
}

func (a *App) SaveSecret(name, desc, value string, act Actor) error {
	if err := a.Box.Put(name, value); err != nil {
		return err
	}
	var s model.SvnSecret
	a.DB.Where("name = ?", name).First(&s)
	s.Name, s.Description = name, desc
	if err := a.DB.Save(&s).Error; err != nil {
		return err
	}
	a.Audit(act, "secret", "save", name, "", true)
	return nil
}

func (a *App) DeleteSecret(name string, act Actor) error {
	if err := a.Box.Delete(name); err != nil {
		return err
	}
	a.DB.Where("name = ?", name).Delete(&model.SvnSecret{})
	a.Audit(act, "secret", "delete", name, "", true)
	return nil
}

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Rigdepot Authors

package dangerous

import (
	"regexp"
	"strings"

	"github.com/code2rich/rigdepot/builtin/checks/internal/envpeers"
	"github.com/code2rich/rigdepot/ext/check"
	"github.com/code2rich/rigdepot/ext/resource"
)

// prodTargetProblem is the problem key of a write or a destructive command aimed at production.
const prodTargetProblem = "prod_target"

// prodKinds are the kinds whose text an AI follows or runs: a skill, a workflow, an agent.
// Environments, servers and databases describe production; they do not act on it.
var prodKinds = map[string]bool{resource.KindSkill: true, resource.KindWorkflow: true, resource.KindAgent: true}

// prodTargets is what a line has to name to be aimed at production: the host names of the
// production environments, servers and databases among the peers, and the codes of the
// production environments. A line naming none of them is never reported, so a resource checked on
// its own (no peers), or one whose repository has no production environment, gets nothing.
type prodTargets struct {
	hosts []string // in lower case
	envs  []string
}

// newProdTargets returns the production targets for the input, or nil when there are none or
// the kind does not act.
func newProdTargets(in check.Input) *prodTargets {
	if !prodKinds[in.Ref.Kind] || len(in.Peers) == 0 {
		return nil
	}
	p := envpeers.New(in.Peers).Production()
	if len(p.Hosts) == 0 && len(p.Envs) == 0 {
		return nil
	}
	return &prodTargets{hosts: p.Hosts, envs: p.Envs}
}

// find returns the production target named first in text, or "" when there is none.
//
// A host name matches in any case, as a whole name: db.shop.example.com is not in
// db.shop.example.com.cn or in xdb.shop.example.com, but it is in user@db.shop.example.com:3306
// and at the end of a sentence. An environment code matches as written (codes are lower case) and
// as a whole word, where a word runs over letters, digits, "-" and "_": shop-prod is in
// --context=shop-prod and deploy/shop-prod/app.yaml, not in shop-prod-mysql or SHOP_PROD.
func (t *prodTargets) find(text string) string {
	best, at := "", -1
	try := func(target string, i int) {
		if i >= 0 && (at < 0 || i < at) {
			best, at = target, i
		}
	}
	lower := strings.ToLower(text)
	for _, h := range t.hosts {
		try(h, wholeIndex(lower, h, true))
	}
	for _, e := range t.envs {
		try(e, wholeIndex(text, e, false))
	}
	return best
}

// wholeIndex returns where word first occurs in text as a whole host name (host) or a whole
// code, or -1.
func wholeIndex(text, word string, host bool) int {
	for off := 0; off < len(text); {
		i := strings.Index(text[off:], word)
		if i < 0 {
			return -1
		}
		i += off
		end := i + len(word)
		before := i == 0 || !wordByte(text[i-1]) && !(host && text[i-1] == '.')
		after := end == len(text) || !wordByte(text[end])
		if host && after && end < len(text) && text[end] == '.' {
			// A dot ends the name only when no further label follows: the end of a sentence.
			after = end+1 == len(text) || !wordByte(text[end+1])
		}
		if before && after {
			return i
		}
		off = i + 1
	}
	return -1
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// prodWrites are the writes and destructive commands, matched on one line. They are wider than the
// other patterns of this rule, which must hold wherever they are written: here the line also has
// to name production, and then changing anything there is the mistake, not only destroying it.
// Reading production (SELECT, kubectl get, tail -f) is not a write; whether an AI may even do
// that is the environment map's and the gate's business, not this rule's.
//
// Comments are not taken out: "--" is also a command line's end of options, as in
// kubectl exec pod -- mysql -e "…", and an AI reads a commented-out statement as an instruction
// all the same.
var prodWrites = []*regexp.Regexp{
	// SQL that changes rows, tables or rights; DELETE and UPDATE count with a WHERE as well.
	sqlDrop,
	sqlTruncate,
	sqlDelete,
	regexp.MustCompile("(?i)\\bupdate\\s+(?:(?:low_priority|ignore|only)\\s+)*[\\w.\"`\\[\\]]+(?:\\s+(?:as\\s+)?\\w+)?\\s+set\\s"),
	regexp.MustCompile("(?i)\\b(?:insert|replace|merge)\\s+(?:(?:low_priority|delayed|high_priority|ignore)\\s+)*into\\s+[A-Za-z_\"`\\[]"),
	regexp.MustCompile("(?i)\\balter\\s+(?:table|database|schema|view|index|user|role|sequence|function|procedure|tablespace)\\s+[A-Za-z_\"`\\[]"),
	regexp.MustCompile("(?i)\\bcreate\\s+(?:or\\s+replace\\s+)?(?:temporary\\s+|unique\\s+)?(?:table|database|schema|view|index|user|role|sequence|function|procedure|trigger|tablespace|extension)\\s+[A-Za-z_\"`\\[]"),
	regexp.MustCompile(`(?i)\brename\s+(?:table|user)\s`),
	regexp.MustCompile(`\b(?:GRANT|REVOKE)\s[^;\n]*\s(?:ON|TO|FROM)\s`),
	// Redis and MongoDB.
	regexp.MustCompile(`(?i)\b(?:flushall|flushdb)\b`),
	regexp.MustCompile(`(?i)\bredis-cli\b.*\s(?:del|unlink|set|setex|mset|hset|hmset|hdel|lpush|rpush|lpop|rpop|sadd|srem|zadd|zrem|expire|persist|rename|config\s+set)(?:\s|$)`),
	regexp.MustCompile(`\.(?:drop|dropDatabase|dropIndex|dropIndexes|deleteOne|deleteMany|remove|insert|insertOne|insertMany|update|updateOne|updateMany|replaceOne|findOneAndDelete|findOneAndUpdate|findOneAndReplace|bulkWrite|renameCollection)\s*\(`),
	// Files and machines.
	regexp.MustCompile("(?:^|[\\s;&|(`'\"])rm\\s+\\S"),
	regexp.MustCompile(`\bfind\b.*\s-delete\b`),
	regexp.MustCompile(`\btruncate\s+(?:-s|--size)`),
	regexp.MustCompile(`\bdd\s.*\bof=`),
	regexp.MustCompile(`\b(?:mkfs(?:\.\w+)?|shred|wipefs)\s`),
	regexp.MustCompile(`\brsync\b[^|;\n]*\s--delete`),
	regexp.MustCompile(`\bkill\s+-(?:9|KILL|s\s+KILL)\b|\b(?:pkill|killall)\s`),
	regexp.MustCompile("\\b(?:shutdown|reboot|halt|poweroff)(?:\\s+(?:-\\S+|now|\\+\\d+))*\\s*(?:$|[;&|'\"`)])"),
	regexp.MustCompile(`\bsystemctl\s+(?:\S+\s+)*?(?:stop|restart|reload|disable|mask|kill)(?:\s|$)`),
	regexp.MustCompile(`\bservice\s+\S+\s+(?:stop|restart)\b`),
	// Clusters, containers and infrastructure.
	regexp.MustCompile(`\bkubectl\s+(?:\S+\s+)*?(?:delete|apply|create|replace|patch|edit|scale|set|drain|cordon|uncordon|taint|label|annotate|rollout\s+(?:restart|undo|pause|resume))(?:\s|$)`),
	regexp.MustCompile(`\bhelm\s+(?:\S+\s+)*?(?:install|upgrade|uninstall|delete|rollback)(?:\s|$)`),
	regexp.MustCompile(`\bdocker(?:-compose|\s+compose)?\s+(?:\S+\s+)*?(?:rm|rmi|stop|kill|restart|prune|down)(?:\s|$)`),
	regexp.MustCompile(`\bterraform\s+(?:\S+\s+)*?(?:apply|destroy|import|taint|state\s+rm)(?:\s|$)`),
	// HTTP requests that change something.
	regexp.MustCompile(`(?i)\bcurl\b[^|;\n]*\s(?:-X\s*|--request[\s=]+)['"]?(?:POST|PUT|PATCH|DELETE)\b`),
	regexp.MustCompile(`\bcurl\b[^|;\n]*\s(?:-d|--data(?:-raw|-binary|-urlencode)?|-F|--form|-T|--upload-file|--json)(?:[\s=@'"]|$)`),
	regexp.MustCompile(`\bhttp(?:ie)?\s+(?:-\S+\s+)*(?:POST|PUT|PATCH|DELETE)\s`),
	regexp.MustCompile(`(?i)\bwget\b[^|;\n]*\s--(?:method[\s=]+['"]?(?:POST|PUT|PATCH|DELETE)\b|post-data|post-file|body-data|body-file)`),
}

// copyCommand is scp or rsync; what follows it up to the end of the command is its arguments.
var copyCommand = regexp.MustCompile(`\b(?:scp|rsync)\s+([^|;&\n]*)`)

// writes reports whether text holds a write or a destructive command. A copy with scp or rsync
// counts when its destination is a production host: copying from production is reading.
func (t *prodTargets) writes(text string) bool {
	for _, re := range prodWrites {
		if re.MatchString(text) {
			return true
		}
	}
	for _, m := range copyCommand.FindAllStringSubmatch(text, -1) {
		args := strings.Fields(m[1])
		if len(args) < 2 {
			continue
		}
		dest := strings.Trim(args[len(args)-1], `"'`+"`")
		if host, _, ok := strings.Cut(dest, ":"); ok && t.find(host) != "" {
			return true
		}
	}
	return false
}

// prodFinding returns the finding for a line that writes to production, if it does. destroys is
// whether the rest of the rule found something destructive on the line already: a destructive
// SQL statement that starts there, or one of the commands that are dangerous anywhere.
func (t *prodTargets) prodFinding(file string, line int, text string, destroys bool) (check.Finding, bool) {
	target := t.find(text)
	if target == "" || !(destroys || t.writes(text)) {
		return check.Finding{}, false
	}
	return check.Finding{
		Rule:     id,
		Severity: check.MustFix,
		File:     file,
		Line:     line,
		Message:  "check." + id + "." + prodTargetProblem,
		Params:   map[string]any{"target": target},
	}, true
}

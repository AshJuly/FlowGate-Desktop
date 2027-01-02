package router

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"golang.org/x/net/idna"

	"FlowGateDesktop/internal/config"
	"FlowGateDesktop/internal/proc"
)

var idnaPermissive = idna.New(idna.MapForLookup(), idna.StrictDomainName(false))

// idnaToASCII converts internationalized (e.g. Chinese) domain labels to lowercase ASCII Punycode
// per label so valid DNS labels containing underscores (like _dmarc.中文.com or 中文_x.com) remain allowed.
func idnaToASCII(domain string) (string, error) {
	// Normalize fullwidth / ideographic dots to ASCII '.'
	normalized := strings.NewReplacer("。", ".", "．", ".", "｡", ".").Replace(domain)
	labels := strings.Split(normalized, ".")
	for i, lbl := range labels {
		if lbl == "" || !containsNonASCII(lbl) {
			labels[i] = strings.ToLower(lbl)
			continue
		}
		ascii, err := idnaPermissive.ToASCII(lbl)
		if err != nil || ascii == "" {
			return "", fmt.Errorf("invalid IDN label %q: %w", lbl, err)
		}
		labels[i] = strings.ToLower(ascii)
	}
	return strings.TrimSuffix(strings.Join(labels, "."), "."), nil
}

// Decision encapsulates the routing outcome for a connection.
type Decision struct {
	Action    string // "proxy" | "direct" | "block"
	AppID     string
	AppName   string
	RuleLabel string
	Reason    string
	Process   string
	PID       uint32
}

// PreviewResult describes how a given domain/URL would be routed under an AppRule.
type PreviewResult struct {
	Host        string `json:"host"`
	Valid       bool   `json:"valid"`
	Action      string `json:"action"`
	RuleLabel   string `json:"ruleLabel"`
	Explanation string `json:"explanation"`
}

// NormalizeDomainPattern converts user input (URLs, wildcards, ports, uppercase, trailing dots,
// and internationalized/Chinese domains via Punycode) into a clean ASCII domain suffix or IP.
func NormalizeDomainPattern(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", false
	}

	// Extract host if user pasted a full URL like https://www.youtube.com/watch?v=1
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", false
		}
		s = u.Host
	} else if slashIdx := strings.IndexAny(s, "/?#"); slashIdx >= 0 {
		s = s[:slashIdx]
	}

	s = strings.TrimSpace(s)
	if h, _, err := net.SplitHostPort(s); err == nil && h != "" {
		s = h
	}
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	s = strings.ToLower(s)

	// Strip Clash/wildcard prefixes: "+.", "*.", "."
	for strings.HasPrefix(s, "+.") || strings.HasPrefix(s, "*.") || strings.HasPrefix(s, ".") {
		if strings.HasPrefix(s, "+.") || strings.HasPrefix(s, "*.") {
			s = s[2:]
		} else {
			s = s[1:]
		}
	}
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return "", false
	}

	// Accept valid IP literals
	if ip := net.ParseIP(s); ip != nil {
		return ip.String(), true
	}

	if s == "localhost" || s == "local" || s == "cn" {
		return s, true
	}

	// Reject obvious invalid punctuation before IDNA conversion
	if strings.ContainsAny(s, " \t\r\n@*$!%^&()=+[]{}\\|;:'\",<>?") {
		return "", false
	}

	// Convert internationalized/Chinese domain names (IDN) to canonical lowercase ASCII punycode
	if containsNonASCII(s) {
		ascii, err := idnaToASCII(s)
		if err != nil || ascii == "" {
			return "", false
		}
		s = strings.ToLower(strings.TrimSuffix(ascii, "."))
	}

	// Validate domain labels
	if len(s) > 253 || strings.ContainsAny(s, " \t\r\n@*$!%^&()=+[]{}\\|;:'\",<>?") {
		return "", false
	}
	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return "", false
	}
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 {
			return "", false
		}
		if lbl[0] == '-' || lbl[len(lbl)-1] == '-' {
			return "", false
		}
		for i := 0; i < len(lbl); i++ {
			ch := lbl[i]
			isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_'
			if !isAlphaNum {
				return "", false
			}
		}
	}
	return s, true
}

func containsNonASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7F {
			return true
		}
	}
	return false
}

// ParseDomainList splits a comma/semicolon/newline/space-separated text block into normalized domains and invalid tokens.
func ParseDomainList(rawText string) (valid []string, invalid []string) {
	seen := make(map[string]struct{})
	tokens := strings.FieldsFunc(rawText, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == '，' || r == '；'
	})
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		norm, ok := NormalizeDomainPattern(tok)
		if !ok {
			invalid = append(invalid, tok)
			continue
		}
		if _, dup := seen[norm]; !dup {
			seen[norm] = struct{}{}
			valid = append(valid, norm)
		}
	}
	return valid, invalid
}

// PreviewRuleDecision evaluates how an AppRule routes a candidate domain or URL.
func PreviewRuleDecision(rule config.AppRule, directDomains []string, bypassLAN bool, rawHost string) PreviewResult {
	host, ok := NormalizeDomainPattern(rawHost)
	if !ok {
		return PreviewResult{
			Host:        strings.TrimSpace(rawHost),
			Valid:       false,
			Explanation: "请输入有效的域名或网址（例如 youtube.com 或 https://github.com）",
		}
	}

	if bypassLAN && isLocalOrPrivateHost(host) {
		return PreviewResult{
			Host:        host,
			Valid:       true,
			Action:      config.ActionDirect,
			RuleLabel:   "局域网直连",
			Explanation: "属于本地或私有局域网地址，始终走直连",
		}
	}

	action, label, explain := evaluateAppRuleOnHost(rule, directDomains, host)
	return PreviewResult{
		Host:        host,
		Valid:       true,
		Action:      action,
		RuleLabel:   label,
		Explanation: explain,
	}
}

func evaluateAppRuleOnHost(matchedApp config.AppRule, directDomains []string, host string) (action, ruleLabel, explanation string) {
	// 1. Scoped mode ("仅指定域名走代理（其余直连）"): MUST NEVER fall through to whole-app proxy even if SubRules is empty!
	if matchedApp.Mode == config.AppModeScoped {
		for _, sr := range matchedApp.SubRules {
			if matchedPat := findMatchingPattern(host, sr.Domains); matchedPat != "" {
				act := sr.Action
				if act == "" {
					act = config.ActionProxy
				}
				return act, sr.Name, fmt.Sprintf("命中子规则「%s」(%s)", sr.Name, matchedPat)
			}
		}

		fallback := matchedApp.FallbackAction
		if fallback != config.ActionDirect && fallback != config.ActionProxy {
			fallback = config.ActionDirect
		}
		if fallback == config.ActionProxy {
			if matchedPat := findMatchingPattern(host, directDomains); matchedPat != "" {
				return config.ActionDirect, "直连豁免域名", fmt.Sprintf("命中全局直连豁免域名 (%s)", matchedPat)
			}
			return config.ActionProxy, "未命中子规则（默认代理）", "未命中任何子规则，按兜底策略走代理"
		}
		return config.ActionDirect, "未命中子规则（其余直连）", "未命中指定域名名单，按策略保持直连"
	}

	// 2. Whole-app mode ("整个应用走代理（指定域名直连）")
	if matchedPat := findMatchingPattern(host, directDomains); matchedPat != "" {
		return config.ActionDirect, "直连豁免域名", fmt.Sprintf("命中直连豁免域名名单 (%s)，保持直连", matchedPat)
	}
	return config.ActionProxy, "全应用代理", "整个应用走代理，且未在直连豁免名单内"
}

// Decide evaluates a connection's owning process tree and target host against the active configuration.
func Decide(cfg config.Config, pinfo proc.ProcessInfo, targetHost string) Decision {
	host := normalizeHost(targetHost)
	procBase := cleanExeName(pinfo.Name)
	if procBase == "" && pinfo.ExePath != "" {
		procBase = cleanExeName(filepath.Base(pinfo.ExePath))
	}

	if cfg.BypassLAN && isLocalOrPrivateHost(host) {
		return Decision{
			Action:    config.ActionDirect,
			AppName:   friendlyProcessName(procBase),
			RuleLabel: "局域网直连",
			Reason:    "本地或私有局域网地址，保持直连",
			Process:   pinfo.Name,
			PID:       pinfo.PID,
		}
	}

	matchedApp := matchAppRule(cfg, pinfo)
	if matchedApp == nil {
		return Decision{
			Action:    config.ActionDirect,
			AppName:   friendlyProcessName(procBase),
			RuleLabel: "未列管直连",
			Reason:    "进程未命中任何启用的应用规则，按默认直连放行",
			Process:   pinfo.Name,
			PID:       pinfo.PID,
		}
	}

	if !matchedApp.Enabled {
		return Decision{
			Action:    config.ActionDirect,
			AppID:     matchedApp.ID,
			AppName:   matchedApp.Name,
			RuleLabel: "规则已暂停",
			Reason:    fmt.Sprintf("命中应用「%s」，但该规则当前已暂停", matchedApp.Name),
			Process:   pinfo.Name,
			PID:       pinfo.PID,
		}
	}

	act, label, explain := evaluateAppRuleOnHost(*matchedApp, cfg.DirectDomains, host)
	return Decision{
		Action:    act,
		AppID:     matchedApp.ID,
		AppName:   matchedApp.Name,
		RuleLabel: label,
		Reason:    explain,
		Process:   pinfo.Name,
		PID:       pinfo.PID,
	}
}

func matchAppRule(cfg config.Config, pinfo proc.ProcessInfo) *config.AppRule {
	type procCand struct {
		base string
		path string
	}
	candidates := make([]procCand, 0, 8)
	selfBase := cleanExeName(pinfo.Name)
	if selfBase == "" && pinfo.ExePath != "" {
		selfBase = cleanExeName(filepath.Base(pinfo.ExePath))
	}
	selfPath := cleanFullPath(pinfo.ExePath)
	if selfBase != "" || selfPath != "" {
		candidates = append(candidates, procCand{base: selfBase, path: selfPath})
	}

	if cfg.FollowProcessTree {
		for idx, anc := range pinfo.Chain {
			// Skip index 0 if identical to self
			cBase := cleanExeName(anc)
			var cPath string
			if idx < len(pinfo.ChainPaths) {
				cPath = cleanFullPath(pinfo.ChainPaths[idx])
			}
			if idx == 0 && cBase == selfBase {
				continue
			}
			if cBase != "" || cPath != "" {
				candidates = append(candidates, procCand{base: cBase, path: cPath})
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	for _, cand := range candidates {
		// Pass 1: exact full-path match takes highest priority (disambiguates same exe name in different directories)
		if cand.path != "" {
			for i := range cfg.Apps {
				app := &cfg.Apps[i]
				if !app.Enabled {
					continue
				}
				for _, rp := range app.ExecutablePaths {
					if cleanFullPath(rp) == cand.path {
						return app
					}
				}
			}
		}

		// Pass 2: basename match (skipping rules that pinned this exact basename to a different non-WindowsApps path
		// when another enabled rule also targets the same basename!)
		if cand.base != "" {
			sameBaseRuleCount := countEnabledRulesWithBase(cfg.Apps, cand.base)
			for i := range cfg.Apps {
				app := &cfg.Apps[i]
				if !app.Enabled {
					continue
				}
				for _, exe := range app.Executables {
					if cleanExeName(filepath.Base(exe)) != cand.base {
						continue
					}
					if sameBaseRuleCount > 1 && cand.path != "" {
						pinnedPath := findRulePathForBase(app.ExecutablePaths, cand.base)
						if pinnedPath != "" && pinnedPath != cand.path {
							continue
						}
					}
					return app
				}
			}
		}
	}
	return nil
}

func countEnabledRulesWithBase(apps []config.AppRule, lowerBase string) int {
	n := 0
	for i := range apps {
		if !apps[i].Enabled {
			continue
		}
		for _, exe := range apps[i].Executables {
			if cleanExeName(filepath.Base(exe)) == lowerBase {
				n++
				break
			}
		}
	}
	return n
}

func findRulePathForBase(paths []string, lowerBase string) string {
	for _, p := range paths {
		if cleanExeName(filepath.Base(p)) == lowerBase {
			return cleanFullPath(p)
		}
	}
	return ""
}

func cleanExeName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func cleanFullPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return strings.ToLower(filepath.Clean(p))
}

func friendlyProcessName(procBase string) string {
	if procBase == "" {
		return "本地进程"
	}
	ext := filepath.Ext(procBase)
	name := strings.TrimSuffix(procBase, ext)
	if name == "" {
		return procBase
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func normalizeHost(h string) string {
	h = strings.TrimSpace(h)
	if sh, _, err := net.SplitHostPort(h); err == nil {
		h = sh
	}
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimSuffix(strings.ToLower(h), ".")
	if containsNonASCII(h) {
		if ascii, err := idnaToASCII(h); err == nil && ascii != "" {
			h = strings.ToLower(strings.TrimSuffix(ascii, "."))
		}
	}
	return h
}

func isLocalOrPrivateHost(host string) bool {
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".lan") {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func findMatchingPattern(host string, patterns []string) string {
	if host == "" {
		return ""
	}
	for _, raw := range patterns {
		p := strings.ToLower(strings.TrimSpace(raw))
		p = strings.TrimPrefix(p, "+.")
		p = strings.TrimPrefix(p, "*.")
		p = strings.TrimPrefix(p, ".")
		p = strings.TrimSuffix(p, ".")
		if p == "" {
			continue
		}
		if containsNonASCII(p) {
			if ascii, err := idnaToASCII(p); err == nil && ascii != "" {
				p = strings.ToLower(strings.TrimSuffix(ascii, "."))
			}
		}
		if host == p || strings.HasSuffix(host, "."+p) {
			return p
		}
	}
	return ""
}

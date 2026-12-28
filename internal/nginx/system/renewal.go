package system

import (
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"snail_tool/internal/nginx/config"
	nginxcontainer "snail_tool/internal/nginx/container"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

func withCertificateLock(fn func() error) error {
	if err := storage.EnsurePrivateDir(ssl.Root); err != nil {
		return err
	}
	lock, err := os.Open(ssl.Root)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("证书管理任务正在运行：%w", err)
	}
	return fn()
}

func IssueCertificate(o ssl.IssueOptions) error {
	return withCertificateLock(func() error {
		if err := ssl.IssueWithOptions(o); err != nil {
			return err
		}
		m, err := detect()
		if err != nil {
			return err
		}
		c := ssl.Certificate{Domain: strings.ToLower(strings.TrimSpace(o.Domain)), Provider: o.Provider, Source: "acme"}
		err = m.deployRound([]ssl.Certificate{c})
		if ssl.Has(c.Domain) {
			err = errors.Join(err, ensureRenewalJob())
		}
		return err
	})
}

func ensureRenewalJob() error {
	_, exists, err := ssl.RenewalStatus()
	// A disabled file is an explicit user preference. Never replace it on issue.
	if err != nil || exists {
		return err
	}
	if err := ssl.EnableRenewal(); err != nil {
		return fmt.Errorf("启用自动续签失败：%w", err)
	}
	return nil
}

// Compare the leaf DER so a PEM reformat or a new intermediate alone cannot
// be mistaken for successful issuance.
func leafFingerprint(path string) (string, error) {
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(data)
	if !exists || block == nil || block.Type != "CERTIFICATE" {
		return "", fmt.Errorf("证书文件无效：%s", path)
	}
	return fmt.Sprintf("%x", sha256.Sum256(block.Bytes)), nil
}

func RenewCertificates() error {
	return withCertificateLock(func() (result error) {
		defer func() {
			result = errors.Join(result, ssl.LogRenewal(result))
		}()
		m, err := detect()
		if err != nil {
			return err
		}
		certs, listErr := ssl.ListAvailable()
		now := time.Now()
		dueBefore := map[string]bool{}
		for i := range certs {
			cert := &certs[i]
			if cert.Source != "acme" {
				continue
			}
			// Keep checking an unchanged leaf even if acme.sh advanced its schedule.
			if cert.PendingLeaf != "" {
				dueBefore[cert.Domain] = true
				continue
			}
			if next, ok, err := ssl.NextRenewalTime(cert.Domain); err == nil && ok && !next.After(now) {
				dueBefore[cert.Domain] = true
				if digest, e := leafFingerprint(cert.Cert); e == nil {
					cert.PendingLeaf = digest
				}
			}
		}
		// A failed authorization for one domain must not block other renewals.
		cronErr := ssl.RunAcme(nil, "--cron")
		deployFailures, deployErr := m.deployRoundErrors(certs)
		trackingErr := m.recordRenewalOutcome(certs, dueBefore, cronErr, deployFailures)
		return errors.Join(listErr, cronErr, deployErr, trackingErr)
	})
}

func (m manager) recordRenewalOutcome(certs []ssl.Certificate, dueBefore map[string]bool, cronErr error, deployFailures map[string]error) error {
	var trackingErr error
	now := time.Now()
	for _, cert := range certs {
		if cert.Source != "acme" {
			continue
		}
		failure := deployFailures[cert.Domain]
		fromDeploy := failure != nil
		if failure == nil {
			next, ok, err := ssl.NextRenewalTime(cert.Domain)
			switch {
			case err != nil:
				failure = fmt.Errorf("读取续签时间失败：%w", err)
			case !ok:
				failure = fmt.Errorf("缺少有效的下次续签时间")
			case !next.After(now):
				if cronErr != nil {
					failure = cronErr
				} else {
					failure = fmt.Errorf("acme.sh 未更新下次续签时间")
				}
			}
		}
		if failure == nil && cert.PendingLeaf != "" {
			after, err := leafFingerprint(cert.Cert)
			if err != nil {
				failure = err
			} else if after == cert.PendingLeaf {
				failure = fmt.Errorf("已到续签时间，但证书未更换")
			}
		}
		if failure != nil && !fromDeploy {
			trackingErr = errors.Join(trackingErr, fmt.Errorf("%s 续签失败：%w", cert.Domain, failure))
		}
		cert.CheckedAt = now.Unix()
		cert.RenewFailed = failure != nil
		if failure != nil {
			cert.Failures++
			cert.LastError = ssl.BriefError(failure)
		} else {
			cert.PendingLeaf = ""
			cert.Failures = 0
			cert.LastError = ""
			if dueBefore[cert.Domain] {
				cert.RenewedAt = now.Unix()
			}
		}
		if err := ssl.WriteMeta(cert); err != nil {
			trackingErr = errors.Join(trackingErr, fmt.Errorf("记录 %s 续签状态失败：%w", cert.Domain, err))
		}
	}
	return trackingErr
}

func pendingPath(name string) string { return filepath.Join(ssl.Dir(name), "pending.json") }

func (m manager) deployRound(certs []ssl.Certificate) error {
	_, err := m.deployRoundErrors(certs)
	return err
}

func (m manager) deployRoundErrors(certs []ssl.Certificate) (map[string]error, error) {
	failures := map[string]error{}
	addFailure := func(name string, err error) {
		if err == nil {
			return
		}
		if failures[name] == nil {
			failures[name] = err
		} else {
			failures[name] = errors.Join(failures[name], err)
		}
	}
	var result error
	var pending []string
	for _, c := range certs {
		if c.Source != "acme" {
			if _, e := os.Lstat(pendingPath(c.Domain)); e == nil {
				pending = append(pending, c.Domain)
			}
			continue
		}
		name := c.Domain
		d, err := m.deploymentFor(name)
		if err == nil {
			var cert, key []byte
			cert, key, err = ssl.StagedPair(name)
			if err == nil {
				var changed bool
				changed, err = m.publish(c, cert, key, d, false)
				if changed {
					fmt.Println("已更新证书", name)
				}
			}
		}
		if err != nil {
			wrapped := fmt.Errorf("%s：%w", name, err)
			result = errors.Join(result, wrapped)
			addFailure(name, wrapped)
			continue
		}
		if _, err = os.Lstat(pendingPath(name)); err == nil {
			pending = append(pending, name)
		} else if !os.IsNotExist(err) {
			wrapped := fmt.Errorf("%s：%w", name, err)
			result = errors.Join(result, wrapped)
			addFailure(name, wrapped)
		}
	}
	pendingFailures, pendingErr := m.applyPendingErrors(pending)
	for name, err := range pendingFailures {
		addFailure(name, err)
	}
	return failures, errors.Join(result, pendingErr)
}

func (m manager) usesCertificate(name string) (bool, error) {
	if !Installed() {
		return false, nil
	}
	main, err := read(m.main)
	if err != nil || !main.Exists {
		return false, err
	}
	d, err := m.deploymentFor(name)
	if err != nil {
		return false, err
	}
	files := []file{main}
	if strings.Contains(main.Text, m.block("http")) {
		list, e := m.list()
		if e != nil {
			return false, e
		}
		for _, f := range list {
			if filepath.Dir(f.Path) == m.dir("http") && strings.HasSuffix(f.Path, ".conf") {
				files = append(files, f)
			}
		}
	}
	for _, f := range files {
		if !strings.Contains(f.Text, d.Cert) && !strings.Contains(f.Text, ssl.CertPath(name)) {
			continue
		}
		cfg, e := config.Parse(f.Text)
		if e != nil {
			return false, e
		}
		for _, directive := range cfg.FindDirectives("ssl_certificate") {
			path := directive.Arg(0)
			if path == d.Cert || path == ssl.CertPath(name) {
				return true, nil
			}
		}
	}
	return false, nil
}

func (m manager) automaticActions(name string) ([]certAction, error) {
	var actions []certAction
	used, err := m.usesCertificate(name)
	if err != nil {
		return nil, err
	}
	if used {
		actions = append(actions, certAction{Kind: "nginx"})
	}
	targets, err := nginxcontainer.CertificateConsumers(name)
	if err != nil {
		return nil, err
	}
	for _, engine := range []string{"docker", "podman"} {
		slices.Sort(targets[engine])
		for _, target := range targets[engine] {
			actions = append(actions, certAction{engine + "-nginx", target})
		}
	}
	return actions, nil
}

func (a certAction) logLabel() string {
	if a.Kind == "command" {
		return "执行自定义命令"
	}
	return a.label()
}

func (a certAction) serviceID() string {
	switch a.Kind {
	case "nginx":
		return "systemd:nginx.service"
	case "reload", "restart":
		return "systemd:" + a.Target
	case "docker", "docker-nginx", "podman", "podman-nginx":
		return strings.Split(a.Kind, "-")[0] + ":" + a.Target
	}
	return ""
}

func (m manager) applyPending(names []string) error {
	_, err := m.applyPendingErrors(names)
	return err
}

// Explicit restart takes precedence over a graceful reload of the same service.
func (m manager) applyPendingErrors(names []string) (map[string]error, error) {
	type plan struct {
		name    string
		actions []certAction
		done    []string
	}
	failures := map[string]error{}
	addFailure := func(name string, err error) {
		if err == nil {
			return
		}
		if failures[name] == nil {
			failures[name] = err
		} else {
			failures[name] = errors.Join(failures[name], err)
		}
	}
	var plans []plan
	preferred := map[string]certAction{}
	var result error
	for _, name := range names {
		p := plan{name: name}
		data, exists, err := storage.ReadRegularFile(pendingPath(name))
		if err != nil {
			result = errors.Join(result, err)
			addFailure(name, err)
			continue
		}
		if !exists {
			continue
		}
		if err = json.Unmarshal(data, &p.done); err != nil {
			result = errors.Join(result, err)
			addFailure(name, err)
			continue
		}
		auto, err := m.automaticActions(name)
		if err != nil {
			wrapped := fmt.Errorf("%s 自动关联失败：%w", name, err)
			result = errors.Join(result, wrapped)
			addFailure(name, wrapped)
			continue
		}
		manual, _, err := m.readActions(name)
		if err != nil {
			result = errors.Join(result, err)
			addFailure(name, err)
			continue
		}
		p.actions = append(manual, auto...)
		for _, a := range p.actions {
			id := a.serviceID()
			if prev, ok := preferred[id]; id != "" && (!ok || a.Kind == "restart" || a.Kind == "docker" || a.Kind == "podman" || prev.Kind == "reload" && a.Kind == "nginx") {
				preferred[id] = a
			}
		}
		plans = append(plans, p)
	}
	ran := map[string]error{}
	for _, p := range plans {
		complete := true
		for _, a := range p.actions {
			id := a.serviceID()
			if id != "" {
				a = preferred[id]
			}
			fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(a.Kind+"\x00"+a.Target)))
			if slices.Contains(p.done, fingerprint) {
				continue
			}
			err, already := ran[id]
			if !already {
				fmt.Println(p.name, a.logLabel())
				if a.Kind == "docker-nginx" || a.Kind == "podman-nginx" {
					if _, err = a.command(); err == nil {
						err = nginxcontainer.CheckAndReload(strings.TrimSuffix(a.Kind, "-nginx"), a.Target)
					}
				} else {
					err = runActions([]certAction{a})
				}
				if id != "" {
					ran[id] = err
				}
			}
			if err != nil {
				complete = false
				wrapped := fmt.Errorf("%s %s 失败，下一轮重试：%w", p.name, a.logLabel(), err)
				result = errors.Join(result, wrapped)
				addFailure(p.name, wrapped)
				continue
			}
			p.done = append(p.done, fingerprint)
			data, _ := json.Marshal(p.done)
			if err = storage.AtomicWriteFile(pendingPath(p.name), data, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true}); err != nil {
				complete = false
				result = errors.Join(result, err)
				addFailure(p.name, err)
				break
			}
		}
		if complete {
			err := storage.RemoveRegularFile(pendingPath(p.name))
			result = errors.Join(result, err)
			addFailure(p.name, err)
		}
	}
	return failures, result
}

// Package diagnostics exercises certificate handling without invoking acme.sh,
// production hooks, cron, Nginx or the live certificate store.
package diagnostics

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
)

const Domain = "diagnostic.test"
const Directory = storage.DataDir + "/cert-diagnostics"

type Action int

const (
	Generate Action = iota
	Issue
	Expiring
	Renew
	Fail
	Reload
)

type Store struct{ dir string }

func Local() Store           { return Store{dir: Directory} }
func (s Store) path() string { return filepath.Join(s.dir, "state.json") }

type Event struct {
	Time   int64
	Result string
}
type state struct {
	Cert, Key []byte
	Status    ssl.Certificate
	Events    []Event
}
type Summary struct {
	Expiry, Source, Serial string
	Failures               int
	Error                  string
	CheckedAt, RenewedAt   int64
	Events                 []Event
}

func (s Store) read() (state, error) {
	raw, ok, err := storage.ReadRegularFile(s.path())
	if err != nil || !ok {
		return state{}, err
	}
	var data state
	if json.Unmarshal(raw, &data) != nil || data.Status.Domain != Domain || len(data.Cert) == 0 {
		return state{}, errors.New("测试记录损坏，请清理测试数据后重试")
	}
	if err := common.ValidateCertData(Domain, data.Cert, data.Key); err != nil {
		return state{}, fmt.Errorf("测试证书无效：%w", err)
	}
	return data, nil
}

func (s Store) Summary() (Summary, error) {
	data, err := s.read()
	if err != nil || len(data.Cert) == 0 {
		return Summary{}, err
	}
	pair, err := tls.X509KeyPair(data.Cert, data.Key)
	if err != nil {
		return Summary{}, err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return Summary{}, err
	}
	meta := data.Status
	return Summary{
		Source: meta.Source, Expiry: common.ExpiryLabel(leaf.NotAfter, time.Now()),
		Serial: leaf.SerialNumber.Text(16), Failures: meta.Failures, Error: meta.LastError,
		CheckedAt: meta.CheckedAt, RenewedAt: meta.RenewedAt, Events: data.Events,
	}, nil
}

func (s Store) locked(fn func() error) error {
	if err := storage.EnsurePrivateDir(s.dir); err != nil {
		return err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("测试目录正忙：%w", err)
	}
	return fn()
}

func (s Store) Clear() error {
	return s.locked(func() error { return errors.Join(s.clearDeployment(), storage.RemoveRegularFile(s.path())) })
}

func (s Store) Run(action Action) (string, error) {
	var result string
	err := s.locked(func() error {
		data, err := s.read()
		if err != nil {
			return err
		}
		now := time.Now()
		if len(data.Cert) == 0 && action != Generate && action != Issue {
			return errors.New("请先生成本地测试证书或模拟申请")
		}
		switch action {
		case Generate, Issue, Expiring, Renew:
			lifetime := 90 * 24 * time.Hour
			if action == Expiring {
				lifetime = 72 * time.Hour
			}
			cert, key, err := issue(now, lifetime, action != Generate)
			if err != nil {
				return err
			}
			if err := common.ValidateCertData(Domain, cert, key); err != nil {
				return err
			}
			data.Cert, data.Key = cert, key
			switch action {
			case Generate, Issue:
				data.Status = ssl.Certificate{Domain: Domain, Source: "本地自签"}
				result = "已生成 90 天自签证书"
				if action == Issue {
					data.Status.Source = "模拟申请"
					result = "已校验 CSR 并由临时测试 CA 签发 90 天证书"
				}
			case Expiring:
				data.Status.Source = "模拟临期"
				result = "已生成剩余约 72 小时的测试证书"
			case Renew:
				data.Status.Source = "模拟续签"
				data.Status.RecordRenewal(now.Unix(), true, nil, nil)
				result = "模拟续签成功，已更换证书并清零失败次数"
			}
		case Fail:
			failure := errors.New("模拟域名验证失败")
			data.Status.RecordRenewal(now.Unix(), false, nil, failure)
			result = "模拟续签失败，保留原证书"
		case Reload:
			if err := s.reload(data.Cert, data.Key); err != nil {
				return err
			}
			result = "模拟重载成功，两次 TLS 握手已确认新证书生效"
		default:
			return errors.New("未知测试操作")
		}
		data.Events = append([]Event{{Time: now.Unix(), Result: result}}, data.Events...)
		data.Events = data.Events[:min(30, len(data.Events))]
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		return storage.AtomicWriteFile(s.path(), raw, storage.AtomicWriteOptions{Mode: 0600, ForceMode: true})
	})
	if err != nil {
		return "", err
	}
	return result, nil
}

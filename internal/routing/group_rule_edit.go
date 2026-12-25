package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Group edits preserve exact existing rows rather than performing the ordinary
// save's intentional process-alias off normalization. Deletion is constrained
// to an ordered subset, and restoration requires a verified completed delete.
const (
	GroupRulesDelete  = "delete"
	GroupRulesRestore = "restore"
	groupReceiptTTL   = 30 * time.Minute
	groupReceiptLimit = 16
)

type groupReceipt struct {
	before, after VPNRuleExpectation
	backup        string
	expires       time.Time
}
type groupReceiptStore struct {
	mu      sync.Mutex
	entries map[string]groupReceipt
}

var groupReceipts = groupReceiptStore{entries: map[string]groupReceipt{}}

func (s *groupReceiptStore) put(id string, receipt groupReceipt, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, r := range s.entries {
		if !now.Before(r.expires) {
			delete(s.entries, key)
		}
	}
	if len(s.entries) >= groupReceiptLimit {
		var oldest string
		for key, r := range s.entries {
			if oldest == "" || r.expires.Before(s.entries[oldest].expires) {
				oldest = key
			}
		}
		delete(s.entries, oldest)
	}
	s.entries[id] = receipt
}
func (s *groupReceiptStore) get(id string, now time.Time) (groupReceipt, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.entries[id]
	if ok && !now.Before(r.expires) {
		delete(s.entries, id)
		ok = false
	}
	return r, ok
}
func (s *groupReceiptStore) consume(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.entries, id)
}

func exactGroupRows(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(raw, "\n")
}
func orderedGroupSubset(before, after []string) bool {
	k := 0
	for _, row := range before {
		if k < len(after) && row == after[k] {
			k++
		}
	}
	return k == len(after)
}

// Off flags use the existing exact-text (case-insensitive) legacy identity,
// not the normalized basename used by ordinary explicit saves.
func exactGroupOffSurvivors(beforeOff string, afterRows []string) string {
	keep := map[string]bool{}
	for _, row := range afterRows {
		keep[strings.ToLower(row)] = true
	}
	result := []string{}
	for _, row := range exactGroupRows(beforeOff) {
		if keep[strings.ToLower(row)] {
			result = append(result, row)
		}
	}
	return strings.Join(result, "\n")
}
func validateExactGroupSnapshot(x VPNRuleExpectation) error {
	if err := ValidateProcessBuckets(x.Buckets); err != nil {
		return err
	}
	if err := ValidateProcessBuckets(x.Off); err != nil {
		return err
	}
	clean, warnings := validateBuckets(x.Buckets)
	if len(warnings) != 0 || clean != x.Buckets {
		return errors.New("групповая операция требует корректных сохранённых строк без автоматической очистки")
	}
	for _, p := range [][2]string{{x.Buckets.VPN, x.Off.VPN}, {x.Buckets.Direct, x.Off.Direct}, {x.Buckets.Zapret, x.Off.Zapret}} {
		if exactGroupOffSurvivors(p[1], exactGroupRows(p[0])) != p[1] {
			return errors.New("сохранённые выключенные правила не соответствуют точным строкам; обновите список")
		}
	}
	return nil
}
func validateExactGroupDelete(before, after VPNRuleExpectation) error {
	if err := validateExactGroupSnapshot(before); err != nil {
		return err
	}
	if err := validateExactGroupSnapshot(after); err != nil {
		return err
	}
	removed := 0
	for _, p := range [][4]string{
		{before.Buckets.VPN, before.Off.VPN, after.Buckets.VPN, after.Off.VPN},
		{before.Buckets.Direct, before.Off.Direct, after.Buckets.Direct, after.Off.Direct},
		{before.Buckets.Zapret, before.Off.Zapret, after.Buckets.Zapret, after.Off.Zapret},
	} {
		oldRows, newRows := exactGroupRows(p[0]), exactGroupRows(p[2])
		if !orderedGroupSubset(oldRows, newRows) || exactGroupOffSurvivors(p[1], newRows) != p[3] {
			return errors.New("групповое удаление не может добавлять, переносить, менять порядок или выключать оставшиеся правила")
		}
		removed += len(oldRows) - len(newRows)
	}
	if removed <= 0 {
		return errors.New("нет правил для группового удаления")
	}
	return nil
}

type groupEditOps struct {
	now          func() time.Time
	load         func() (VPNRuleExpectation, error)
	backup       func(VPNRuleExpectation) (string, error)
	verifyBackup func(string, VPNRuleExpectation) error
	apply        func(context.Context, VPNRuleExpectation, VPNRuleExpectation) error
	succeeded    func(string) bool
}

func groupEditPreflight(store *groupReceiptStore, ops groupEditOps, kind, receiptID string, expected *VPNRuleExpectation, target VPNRuleExpectation) (groupReceipt, error) {
	if expected == nil {
		return groupReceipt{}, errors.New("для групповой операции необходим точный предыдущий снимок")
	}
	switch kind {
	case GroupRulesDelete:
		if receiptID != "" {
			return groupReceipt{}, errors.New("лишний идентификатор восстановления")
		}
		return groupReceipt{}, validateExactGroupDelete(*expected, target)
	case GroupRulesRestore:
		r, ok := store.get(receiptID, ops.now())
		if !ok || !ops.succeeded(receiptID) || r.after != *expected || r.before != target {
			return groupReceipt{}, errors.New("восстановление не соответствует завершённому групповому удалению или правила изменились")
		}
		if err := validateExactGroupDelete(r.before, r.after); err != nil {
			return groupReceipt{}, err
		}
		return r, nil
	default:
		return groupReceipt{}, errors.New("неизвестная групповая операция")
	}
}
func runGroupEdit(ctx context.Context, store *groupReceiptStore, ops groupEditOps, kind, receiptID, jobID string, expected *VPNRuleExpectation, target VPNRuleExpectation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if jobID == "" {
		return errors.New("не задан идентификатор групповой операции")
	}
	r, err := groupEditPreflight(store, ops, kind, receiptID, expected, target)
	if err != nil {
		return err
	}
	current, err := ops.load()
	if err != nil {
		return err
	}
	if current != *expected {
		return errors.New("правила изменились; обновите список и повторите")
	}
	if kind == GroupRulesRestore {
		if err := ops.verifyBackup(r.backup, r.before); err != nil {
			return err
		}
	}
	backup, err := ops.backup(*expected)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := ops.apply(ctx, *expected, target); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	actual, err := ops.load()
	if err != nil {
		return err
	}
	if actual != target {
		return errors.New("сохранённые правила отличаются; восстановление не подтверждено")
	}
	if kind == GroupRulesDelete {
		store.put(jobID, groupReceipt{before: *expected, after: target, backup: backup, expires: ops.now().Add(groupReceiptTTL)}, ops.now())
	} else {
		store.consume(receiptID)
	}
	return nil
}
func currentGroupRules() (VPNRuleExpectation, error) {
	c, err := loadChecked()
	if err != nil {
		return VPNRuleExpectation{}, err
	}
	return VPNRuleExpectation{Buckets: c.VPN.Buckets, Off: c.VPN.BucketsOff}, nil
}
func verifyGroupBackup(file string, expected VPNRuleExpectation) error {
	backup, err := app.ReadStoredBackup(file)
	if err != nil {
		return fmt.Errorf("резервная копия группы недоступна: %w", err)
	}
	data, ok := backup.FileData("state/routing.json")
	var cfg Config
	if !backup.Complete() || !ok || json.Unmarshal(data, &cfg) != nil || cfg.VPN.Buckets != expected.Buckets || cfg.VPN.BucketsOff != expected.Off {
		return errors.New("резервная копия группы не соответствует точным предыдущим правилам")
	}
	return nil
}
func actualGroupEditOps() groupEditOps {
	return groupEditOps{
		now: time.Now, load: currentGroupRules,
		backup: func(expected VPNRuleExpectation) (string, error) {
			info, err := app.AutoBackupInfo("перед групповой операцией маршрутов")
			if err != nil {
				return "", err
			}
			if err := verifyGroupBackup(info.File, expected); err != nil {
				return "", err
			}
			return info.File, nil
		},
		verifyBackup: verifyGroupBackup,
		apply: func(ctx context.Context, expected, target VPNRuleExpectation) error {
			mu.Lock()
			c := Load()
			mu.Unlock()
			c.VPN.Buckets = target.Buckets
			c.VPN.BucketsOff = target.Off
			return applyWithRuleExpectation(ctx, c, nil, &expected, true)
		},
		succeeded: func(id string) bool {
			st := app.JobState(id)
			return st.Exists && !st.Running && !st.Failed && !st.Interrupted
		},
	}
}

// Validate before scheduling the background operation. Recheck under the same
// routing guard before backup and again through the normal atomic CAS apply.
func ValidateGroupRuleEdit(kind, receipt string, b, off VPNBuckets, expected *VPNRuleExpectation) error {
	_, err := groupEditPreflight(&groupReceipts, actualGroupEditOps(), kind, receipt, expected, VPNRuleExpectation{Buckets: b, Off: off})
	return err
}
func VPNGroupRuleEdit(ctx context.Context, kind, receipt, jobID string, b, off VPNBuckets, expected *VPNRuleExpectation) error {
	return runGroupEdit(ctx, &groupReceipts, actualGroupEditOps(), kind, receipt, jobID, expected, VPNRuleExpectation{Buckets: b, Off: off})
}

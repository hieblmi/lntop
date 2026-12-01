package models

import (
	"context"
	"sort"
	"sync"

	netmodels "github.com/hieblmi/lntop/network/models"
)

type ReceivedSort func(*netmodels.Invoice, *netmodels.Invoice) bool

type Received struct {
	Status        string
	hashes        map[string]struct{}
	list          []*netmodels.Invoice
	sort          ReceivedSort
	mu            sync.RWMutex
	StartDateUnix int64
}

func (r *Received) List() []*netmodels.Invoice { return r.list }
func (r *Received) Len() int                   { return len(r.list) }
func (r *Received) Swap(i, j int)              { r.list[i], r.list[j] = r.list[j], r.list[i] }
func (r *Received) Less(i, j int) bool         { return r.sort(r.list[i], r.list[j]) }

func (r *Received) Sort(s ReceivedSort) {
	if s == nil {
		return
	}
	r.sort = s
	sort.Sort(r)
}

func (r *Received) AddPage(invoices []*netmodels.Invoice) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hashes == nil {
		r.hashes = make(map[string]struct{})
	}
	before := len(r.list)
	for _, inv := range invoices {
		if inv == nil || !inv.Settled || (inv.SettleDate > 0 && inv.SettleDate < r.StartDateUnix) {
			continue
		}
		hash := inv.GetRHash()
		if _, exists := r.hashes[hash]; exists {
			continue
		}
		r.hashes[hash] = struct{}{}
		r.list = append(r.list, inv)
	}
	if len(r.list) != before && r.sort != nil {
		sort.Sort(r)
	}
}

func (r *Received) Reset(startDateUnix int64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.StartDateUnix = startDateUnix
	r.list = nil
	clear(r.hashes)
}

// RefreshReceived consumes an update (expected *netmodels.Invoice) and updates the list.
func (m *Models) RefreshReceived(update interface{}) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		inv, ok := update.(*netmodels.Invoice)
		if !ok {
			return nil
		}
		m.Received.AddPage([]*netmodels.Invoice{inv})
		return nil
	}
}

package models

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/hieblmi/lntop/app"
	"github.com/hieblmi/lntop/logging"
	"github.com/hieblmi/lntop/network"
	"github.com/hieblmi/lntop/network/models"
	"github.com/hieblmi/lntop/network/options"
)

type Models struct {
	logger          logging.Logger
	network         *network.Network
	Info            *Info
	Channels        *Channels
	WalletBalance   *WalletBalance
	ChannelsBalance *ChannelsBalance
	Transactions    *Transactions
	RoutingLog      *RoutingLog
	FwdingHist      *FwdingHist
	Received        *Received
	Payments        *Payments
	LoopInfo        *LoopInfoModel
	LoopSwaps       *LoopSwaps
	LoopDeposits    *LoopDeposits
}

func New(app *app.App) *Models {
	fwdingHist := FwdingHist{}
	startTime, maxNumEvents := "-12h", "333"
	if view := app.Config.Views.FwdingHist; view != nil {
		startTime = view.Options.GetOption("START_TIME", "start_time")
		maxNumEvents = view.Options.GetOption("MAX_NUM_EVENTS", "max_num_events")
	}

	if startTime != "" {
		fwdingHist.StartTime = startTime
	}

	if maxNumEvents != "" {
		max, err := strconv.ParseUint(maxNumEvents, 10, 32)
		if err != nil {
			app.Logger.Info("Couldn't parse the maximum number of forwarding events.")
		} else {
			fwdingHist.MaxNumEvents = uint32(max)
		}
	}

	rec := &Received{}
	// Parse optional start date for the Received tab in format YYYY-MM-DD
	if app.Config != nil && app.Config.Views.Received != nil {
		if sd := app.Config.Views.Received.Options.GetOption("START_DATE", "start_date"); sd != "" {
			// Interpret the date in the user's local timezone at local midnight
			if t, err := time.ParseInLocation("2006-01-02", sd, time.Local); err == nil {
				localMidnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
				rec.StartDateUnix = localMidnight.Unix()
			} else {
				app.Logger.Info("Couldn't parse RECEIVED start date, expected YYYY-MM-DD", logging.String("value", sd), logging.Error(err))
			}
		}
	}

	return &Models{
		logger:          app.Logger.With(logging.String("logger", "models")),
		network:         app.Network,
		Info:            &Info{},
		Channels:        NewChannels(),
		WalletBalance:   &WalletBalance{},
		ChannelsBalance: &ChannelsBalance{},
		Transactions:    &Transactions{},
		RoutingLog:      &RoutingLog{},
		FwdingHist:      &fwdingHist,
		Received:        rec,
		Payments:        &Payments{},
		LoopInfo:        &LoopInfoModel{},
		LoopSwaps:       &LoopSwaps{},
		LoopDeposits:    &LoopDeposits{},
	}
}

type Info struct {
	*models.Info
}

func (m *Models) RefreshInfo(ctx context.Context) error {
	info, err := m.network.Info(ctx)
	if err != nil {
		return err
	}
	m.ApplyInfo(info)
	return nil
}

func (m *Models) RefreshForwardingHistory(ctx context.Context) error {
	forwardingEvents, err := m.network.GetForwardingHistory(ctx, m.FwdingHist.StartTime, m.FwdingHist.MaxNumEvents)
	if err != nil {
		return err
	}

	m.ApplyForwardingHistory(forwardingEvents)

	return nil
}

func (m *Models) RefreshChannels(ctx context.Context) error {
	channels, err := m.network.ListChannels(ctx, options.WithChannelPending)
	if err != nil {
		return err
	}
	index := map[string]*models.Channel{}
	for i := range channels {
		index[channels[i].ChannelPoint] = channels[i]
		if channels[i].ID > 0 {
			channels[i].Age = m.Info.BlockHeight - uint32(channels[i].ID>>40)
		}
		if !m.Channels.Contains(channels[i]) {
			m.Channels.Add(channels[i])
		}
		channel := m.Channels.GetByChanPoint(channels[i].ChannelPoint)
		if channel != nil &&
			(channel.UpdatesCount < channels[i].UpdatesCount ||
				channel.LastUpdate == nil || channel.LocalPolicy == nil || channel.RemotePolicy == nil) {
			err := m.network.GetChannelInfo(ctx, channels[i])
			if err != nil {
				return err
			}

			if channels[i].Node == nil {
				channels[i].Node, err = m.network.GetNode(ctx,
					channels[i].RemotePubKey, false)
				if err != nil {
					m.logger.Debug("refreshChannels: cannot find Node",
						logging.String("pubkey", channels[i].RemotePubKey))
				}
			}
		}

		m.Channels.Update(channels[i])
	}
	for _, c := range m.Channels.List() {
		if _, ok := index[c.ChannelPoint]; !ok {
			c.Status = models.ChannelClosed
		}
	}
	return nil
}

type WalletBalance struct {
	*models.WalletBalance
}

func (m *Models) RefreshWalletBalance(ctx context.Context) error {
	balance, err := m.network.GetWalletBalance(ctx)
	if err != nil {
		return err
	}
	m.ApplyWalletBalance(balance)
	return nil
}

type ChannelsBalance struct {
	*models.ChannelsBalance
}

func (m *Models) RefreshChannelsBalance(ctx context.Context) error {
	balance, err := m.network.GetChannelsBalance(ctx)
	if err != nil {
		return err
	}
	m.ApplyChannelsBalance(balance)
	return nil
}

type RoutingLog struct {
	Log  []*models.RoutingEvent
	sort RoutingSort
	mu   sync.RWMutex
}

const MaxRoutingEvents = 512 // 8K monitor @ 8px per line = 540

func (m *Models) RefreshRouting(update interface{}) func(context.Context) error {
	return (func(ctx context.Context) error {
		hu, ok := update.(*models.RoutingEvent)
		if ok {
			m.RoutingLog.Upsert(hu)
		} else {
			m.logger.Error("refreshRouting: invalid event data")
		}
		return nil
	})
}

func (m *Models) RefreshPolicies(update interface{}) func(context.Context) error {
	return func(ctx context.Context) error {
		for _, chanpoint := range update.(*models.ChannelEdgeUpdate).ChanPoints {
			if m.Channels.Contains(&models.Channel{ChannelPoint: chanpoint}) {
				m.logger.Debug("updating channel", logging.String("chanpoint", chanpoint))
				channel := m.Channels.GetByChanPoint(chanpoint)
				err := m.network.GetChannelInfo(ctx, channel)
				if err != nil {
					m.logger.Error("error updating channel info", logging.Error(err))
				}
			}
		}
		return nil
	}
}

func (m *Models) RefreshCurrentNode(ctx context.Context) (err error) {
	cur := m.Channels.Current()
	if cur != nil {
		node, err := m.network.GetNode(ctx, cur.RemotePubKey, true)
		if err != nil {
			return err
		}
		m.ApplyCurrentNode(node)
	}
	return
}

func (m *Models) ApplyInfo(info *models.Info) {
	*m.Info = Info{info}
}

func (m *Models) ApplyWalletBalance(balance *models.WalletBalance) {
	*m.WalletBalance = WalletBalance{balance}
}

func (m *Models) ApplyChannelsBalance(balance *models.ChannelsBalance) {
	*m.ChannelsBalance = ChannelsBalance{balance}
}

func (m *Models) ApplyTransactions(transactions []*models.Transaction) {
	for i := range transactions {
		m.Transactions.Update(transactions[i])
	}
}

func (m *Models) ApplyForwardingHistory(events []*models.ForwardingEvent) {
	m.FwdingHist.Update(events)
}

func (m *Models) ApplyReceived(invoices []*models.Invoice) {
	m.Received.Reset(m.Received.StartDateUnix)
	for _, inv := range invoices {
		if inv == nil || !inv.Settled {
			continue
		}
		m.Received.Add(inv)
	}
}

func (m *Models) ApplyPayments(payments []*models.Payment) {
	m.Payments.Reset()
	for _, payment := range payments {
		m.Payments.Add(payment)
	}
}

func (m *Models) ApplyChannels(channels []*models.Channel) {
	index := map[string]*models.Channel{}
	for i := range channels {
		index[channels[i].ChannelPoint] = channels[i]
		if !m.Channels.Contains(channels[i]) {
			m.Channels.Add(channels[i])
		}
		m.Channels.Update(channels[i])
	}
	for _, c := range m.Channels.List() {
		if _, ok := index[c.ChannelPoint]; !ok {
			c.Status = models.ChannelClosed
		}
	}
}

func (m *Models) ApplyCurrentNode(node *models.Node) {
	m.Channels.CurrentNode = node
}

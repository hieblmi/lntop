package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/hieblmi/lntop/logging"
	"github.com/hieblmi/lntop/network"
	netmodels "github.com/hieblmi/lntop/network/models"
	"github.com/hieblmi/lntop/network/options"
)

type channelSnapshot struct {
	hasNode         bool
	updatesCount    uint64
	hasLastUpdate   bool
	hasLocalPolicy  bool
	hasRemotePolicy bool
}

func loadInfoCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		info, err := net.Info(ctx)
		return infoLoadedMsg{info: info, err: err}
	}
}

func loadWalletBalanceCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		balance, err := net.GetWalletBalance(ctx)
		return walletBalanceLoadedMsg{balance: balance, err: err}
	}
}

func loadChannelsBalanceCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		balance, err := net.GetChannelsBalance(ctx)
		return channelsBalanceLoadedMsg{balance: balance, err: err}
	}
}

func loadTransactionsCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		txs, err := net.GetTransactions(ctx)
		return transactionsLoadedMsg{transactions: txs, err: err}
	}
}

func loadForwardingHistoryCmd(net *network.Network, startTime string, max uint32) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		events, err := net.GetForwardingHistory(ctx, startTime, max)
		return forwardingHistoryLoadedMsg{startTime: startTime, maxEvents: max, events: events, err: err}
	}
}

func loadCurrentNodeCmd(net *network.Network, pubkey string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		node, err := net.GetNode(ctx, pubkey, true)
		return currentNodeLoadedMsg{pubkey: pubkey, node: node, err: err}
	}
}

func loadReceivedCmd(net *network.Network, offset uint64, startDate int64) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		invoices, next, err := net.ListInvoicePage(ctx, offset)
		return receivedLoadedMsg{invoices: invoices, offset: offset, next: next, startDate: startDate, err: err}
	}
}

func loadPaymentsCmd(net *network.Network, logger logging.Logger) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		payments, err := net.ListPayments(ctx)
		if err != nil {
			return paymentsLoadedMsg{err: err}
		}

		// Resolve node aliases for route hops, caching lookups.
		aliasCache := make(map[string]string)
		resolveHops := func(hops []*netmodels.Hop) {
			for _, hop := range hops {
				if hop.PubKey == "" {
					continue
				}
				if alias, ok := aliasCache[hop.PubKey]; ok {
					hop.Alias = alias
					continue
				}
				node, err := net.GetNode(ctx, hop.PubKey, false)
				if err != nil {
					logger.Debug("loadPaymentsCmd: cannot resolve hop alias",
						logging.String("pubkey", hop.PubKey))
					aliasCache[hop.PubKey] = ""
				} else {
					hop.Alias = node.Alias
					aliasCache[hop.PubKey] = node.Alias
				}
			}
		}

		for _, p := range payments {
			if p.Route != nil {
				resolveHops(p.Route.Hops)
			}
			for _, a := range p.AttemptDetails {
				if a.Route != nil {
					resolveHops(a.Route.Hops)
				}
			}
		}

		return paymentsLoadedMsg{payments: payments}
	}
}

func loadLoopInfoCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		if net.Loop == nil {
			return loopInfoLoadedMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		info, err := net.Loop.GetInfo(ctx)
		if err != nil {
			return loopInfoLoadedMsg{err: err}
		}
		// Augment with autoloop status + static-address summary; both
		// tolerate failure and just leave the fields zero.
		net.Loop.FillAutoloop(ctx, info)
		net.Loop.FillStaticSummary(ctx, info)
		return loopInfoLoadedMsg{info: info}
	}
}

func loadLoopSwapsCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		if net.Loop == nil {
			return loopSwapsLoadedMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		swaps, err := net.Loop.ListSwaps(ctx)
		return loopSwapsLoadedMsg{swaps: swaps, err: err}
	}
}

func loadLoopDepositsCmd(net *network.Network) tea.Cmd {
	return func() tea.Msg {
		if net.Loop == nil {
			return loopDepositsLoadedMsg{}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		deposits, err := net.Loop.ListDeposits(ctx)
		return loopDepositsLoadedMsg{deposits: deposits, err: err}
	}
}

func loadChannelsCmd(net *network.Network, logger logging.Logger, blockHeight uint32, snapshot map[string]channelSnapshot) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		channels, err := net.ListChannels(ctx, options.WithChannelPending)
		if err != nil {
			return channelsLoadedMsg{err: err}
		}

		for i := range channels {
			if channels[i].ID > 0 && blockHeight > 0 {
				channels[i].Age = blockHeight - uint32(channels[i].ID>>40)
			}

			snap, ok := snapshot[channels[i].ChannelPoint]
			needsInfo := !ok || snap.updatesCount < channels[i].UpdatesCount ||
				!snap.hasLastUpdate || !snap.hasLocalPolicy || !snap.hasRemotePolicy
			if ctx.Err() != nil {
				continue
			}
			if needsInfo {
				if err := net.GetChannelInfo(ctx, channels[i]); err != nil {
					logger.Debug("channel policy unavailable", logging.Error(err))
				}
			}

			if !snap.hasNode && ctx.Err() == nil {
				node, err := net.GetNode(ctx, channels[i].RemotePubKey, false)
				if err != nil {
					logger.Debug("loadChannelsCmd: cannot find Node", logging.String("pubkey", channels[i].RemotePubKey))
				} else {
					channels[i].Node = node
				}
			}
		}

		return channelsLoadedMsg{channels: channels}
	}
}

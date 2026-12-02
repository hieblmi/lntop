package ui

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/hieblmi/lntop/app"
	"github.com/hieblmi/lntop/events"
	"github.com/hieblmi/lntop/logging"
	netmodels "github.com/hieblmi/lntop/network/models"
	"github.com/hieblmi/lntop/ui/models"
	"github.com/hieblmi/lntop/ui/views"
)

type model struct {
	app    *app.App
	logger logging.Logger
	models *models.Models
	views  *views.Views
	sub    chan *events.Event

	width, height int

	activeView        string
	inDetail          bool
	menuOpen          bool
	pulseFrame        int
	pulseActive       bool
	loopRefreshActive bool

	infoLoading              bool
	walletBalanceLoading     bool
	channelsBalanceLoading   bool
	transactionsLoading      bool
	forwardingHistLoading    bool
	forwardingWindowInput    string
	forwardingMaxEventsInput string
	receivedStartDateInput   string
	settingsOpen             bool
	settingsCursor           int
	settingsErr              string
	channelsLoading          bool
	receivedLoading          bool
	receivedOffset           uint64
	paymentsLoading          bool
	currentNodeLoading       bool
	loopInfoLoading          bool
	loopSwapsLoading         bool
	loopDepositsLoading      bool

	startupActive    bool
	startupFinishing bool
	startupTasks     map[string]bool
	startupWaiting   string
}

var startupTaskLabels = []struct {
	key   string
	label string
}{
	{"info", "Node info"},
	{"wallet", "Wallet balance"},
	{"channels_balance", "Channel balances"},
	{"transactions", "Transactions"},
	{"forwarding", "Forwarding history"},
	{"payments", "Payments"},
	{"channels", "Channels"},
}

// startupLoopTaskLabels are appended to startupTaskLabels when loopd is
// enabled. Kept separate so non-loop installs see the same progress UI as
// before.
var startupLoopTaskLabels = []struct {
	key   string
	label string
}{
	{"loop_info", "Loop info"},
	{"loop_swaps", "Loop swaps"},
	{"loop_deposits", "Loop deposits"},
}

var forwardingWindowRE = regexp.MustCompile(`^(|-\d{1,18}[smhdwMy]|\d+)$`)
var settingsDateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

const (
	settingsFieldForwardingWindow = iota
	settingsFieldForwardingMaxEvents
	settingsFieldReceivedStartDate
	settingsFieldCount
)

func newModel(a *app.App, sub chan *events.Event) *model {
	m := models.New(a)
	loopEnabled := a.Network != nil && a.Network.Loop != nil
	return &model{
		app:        a,
		logger:     a.Logger.With(logging.String("logger", "ui")),
		models:     m,
		views:      views.New(a.Config.Views, m, loopEnabled),
		sub:        sub,
		activeView: views.CHANNELS,
	}
}

func (m *model) Init() tea.Cmd {
	m.startInitialLoad()
	cmds := []tea.Cmd{
		waitForEvent(m.sub),
		m.ensurePulseTick(),
		m.loadInfoCmd(),
		m.loadWalletBalanceCmd(),
		m.loadChannelsBalanceCmd(),
		m.loadTransactionsCmd(),
		m.loadForwardingHistoryCmd(),
		m.loadPaymentsCmd(),
		m.loadChannelsCmd(),
	}
	if m.loopEnabled() {
		cmds = append(cmds,
			m.loadLoopInfoCmd(),
			m.loadLoopSwapsCmd(),
			m.loadLoopDepositsCmd())
	}
	return tea.Batch(cmds...)
}

func (m *model) loopEnabled() bool {
	return m.app != nil && m.app.Network != nil && m.app.Network.Loop != nil
}

func pulseTickCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg {
		return pulseTickMsg{}
	})
}

func loopViewRefreshTickCmd() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg {
		return loopViewRefreshTickMsg{}
	})
}

func startupCompleteCmd() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg {
		return startupCompleteMsg{}
	})
}

func startupRetryCmd(task string) tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg {
		return startupRetryMsg{task: task}
	})
}

func (m *model) loadInitialData(ctx context.Context) {
	fns := []func(context.Context) error{
		m.models.RefreshInfo,
		m.models.RefreshWalletBalance,
		m.models.RefreshChannelsBalance,
		m.models.RefreshTransactions,
		m.models.RefreshForwardingHistory,
		m.models.RefreshPaymentsFromNetwork,
		m.models.RefreshChannels,
	}
	for _, fn := range fns {
		if err := fn(ctx); err != nil {
			m.logger.Error("init", logging.Error(err))
		}
	}
}

func waitForEvent(sub chan *events.Event) tea.Cmd {
	return func() tea.Msg {
		event, ok := <-sub
		if !ok {
			return tea.Quit()
		}
		return eventMsg{event}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case eventMsg:
		return m, tea.Batch(waitForEvent(m.sub), m.handleEvent(msg.event), m.ensurePulseTick())

	case pulseTickMsg:
		m.pulseFrame++
		if m.shouldAnimate() {
			m.pulseActive = true
			return m, pulseTickCmd()
		}
		m.pulseActive = false
		return m, nil

	case loopViewRefreshTickMsg:
		m.loopRefreshActive = false
		return m, m.refreshVisibleLoopCmd()

	case startupCompleteMsg:
		if m.startupFinishing && !m.hasStartupLoadsInFlight() && len(m.startupTasks) == 0 {
			m.startupActive = false
			m.startupFinishing = false
			m.startupWaiting = ""
			return m, m.loadReceivedCmd()
		}
		return m, nil

	case startupRetryMsg:
		if !m.startupActive || !m.startupTasks[msg.task] {
			return m, nil
		}
		return m, m.startupRetryTaskCmd(msg.task)

	case infoLoadedMsg:
		m.infoLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Node info"
			m.logger.Error("refresh info failed", logging.Error(msg.err))
			return m, startupRetryCmd("info")
		}
		m.models.ApplyInfo(msg.info)
		m.finishStartupTask("info")
		return m, tea.Batch(m.ensurePulseTick(), m.refreshChannelAgesIfNeeded(), m.completeStartupCmdIfReady())

	case walletBalanceLoadedMsg:
		m.walletBalanceLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Wallet balance"
			m.logger.Error("refresh wallet balance failed", logging.Error(msg.err))
			return m, startupRetryCmd("wallet")
		}
		m.models.ApplyWalletBalance(msg.balance)
		m.finishStartupTask("wallet")
		return m, m.completeStartupCmdIfReady()

	case channelsBalanceLoadedMsg:
		m.channelsBalanceLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Channel balances"
			m.logger.Error("refresh channels balance failed", logging.Error(msg.err))
			return m, startupRetryCmd("channels_balance")
		}
		m.models.ApplyChannelsBalance(msg.balance)
		m.finishStartupTask("channels_balance")
		return m, m.completeStartupCmdIfReady()

	case transactionsLoadedMsg:
		m.transactionsLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Transactions"
			m.logger.Error("refresh transactions failed", logging.Error(msg.err))
			return m, startupRetryCmd("transactions")
		}
		m.models.ApplyTransactions(msg.transactions)
		m.finishStartupTask("transactions")
		return m, m.completeStartupCmdIfReady()

	case forwardingHistoryLoadedMsg:
		m.forwardingHistLoading = false
		if msg.startTime != m.models.FwdingHist.StartTime || msg.maxEvents != m.models.FwdingHist.MaxNumEvents {
			return m, tea.Batch(m.loadForwardingHistoryCmd(), m.ensurePulseTick())
		}
		if msg.err != nil {
			m.startupWaiting = "Retrying Forwarding history"
			m.logger.Error("refresh forwarding history failed", logging.Error(msg.err))
			return m, startupRetryCmd("forwarding")
		}
		m.models.ApplyForwardingHistory(msg.events)
		m.finishStartupTask("forwarding")
		return m, m.completeStartupCmdIfReady()

	case channelsLoadedMsg:
		m.channelsLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Channels: " + msg.err.Error()
			m.logger.Error("refresh channels failed", logging.Error(msg.err))
			return m, startupRetryCmd("channels")
		}
		m.models.ApplyChannels(msg.channels)
		m.finishStartupTask("channels")
		return m, m.completeStartupCmdIfReady()

	case receivedLoadedMsg:
		m.receivedLoading = false
		rec := m.models.Received
		if msg.startDate != rec.StartDateUnix || msg.offset != m.receivedOffset {
			return m, m.loadReceivedCmd()
		}
		if msg.err != nil {
			rec.Status = "Invoice history: " + msg.err.Error() + " (r to retry)"
			return m, nil
		}
		rec.AddPage(msg.invoices)
		m.receivedOffset = msg.next
		if msg.next != 0 {
			return m, m.loadReceivedCmd()
		}
		rec.Status = ""
		return m, nil

	case paymentsLoadedMsg:
		m.paymentsLoading = false
		if msg.err != nil {
			m.startupWaiting = "Retrying Payments"
			m.logger.Error("refresh payments failed", logging.Error(msg.err))
			return m, startupRetryCmd("payments")
		}
		m.models.ApplyPayments(msg.payments)
		m.finishStartupTask("payments")
		return m, m.completeStartupCmdIfReady()

	case currentNodeLoadedMsg:
		m.currentNodeLoading = false
		cur := m.models.Channels.Current()
		if cur == nil || !m.inDetail || m.activeView != views.CHANNELS {
			return m, nil
		}
		if cur.RemotePubKey != msg.pubkey {
			// A different peer was selected while this lookup was in flight.
			return m, m.loadCurrentNodeCmd(cur.RemotePubKey)
		}
		if msg.err != nil {
			m.logger.Error("refresh current node failed", logging.Error(msg.err))
			m.views.Channel.LookupStatus = "Peer lookup failed: " + msg.err.Error()
			return m, nil
		}
		if msg.node == nil || msg.node.PubKey != msg.pubkey {
			m.views.Channel.LookupStatus = "Peer information unavailable"
			return m, nil
		}
		m.models.ApplyCurrentNode(msg.node)
		m.views.Channel.LookupStatus = "Peer policy counts refreshed"
		return m, nil

	case loopInfoLoadedMsg:
		m.loopInfoLoading = false
		if msg.err != nil {
			m.logger.Error("refresh loop info failed", logging.Error(msg.err))
			m.views.Loop.Error = msg.err.Error()
		} else if msg.info != nil {
			m.models.ApplyLoopInfo(msg.info)
			m.views.Loop.Error = ""
		}
		m.finishStartupTask("loop_info")
		return m, m.completeStartupCmdIfReady()

	case loopSwapsLoadedMsg:
		m.loopSwapsLoading = false
		if msg.err != nil {
			m.logger.Error("refresh loop swaps failed", logging.Error(msg.err))
			m.views.Loop.Error = msg.err.Error()
		} else {
			m.models.ApplyLoopSwaps(msg.swaps)
			m.views.Loop.Error = ""
		}
		m.finishStartupTask("loop_swaps")
		return m, m.completeStartupCmdIfReady()

	case loopDepositsLoadedMsg:
		m.loopDepositsLoading = false
		if msg.err != nil {
			m.logger.Error("refresh loop deposits failed", logging.Error(msg.err))
			m.views.Loop.Error = msg.err.Error()
		} else {
			m.models.ApplyLoopDeposits(msg.deposits)
			m.views.Loop.Error = ""
		}
		m.finishStartupTask("loop_deposits")
		return m, m.completeStartupCmdIfReady()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *model) handleEvent(e *events.Event) tea.Cmd {
	m.logger.Debug("event received", logging.String("type", e.Type))
	var cmds []tea.Cmd
	switch e.Type {
	case events.TransactionCreated:
		cmds = append(cmds, m.loadInfoCmd(), m.loadWalletBalanceCmd(), m.loadTransactionsCmd())
	case events.BlockReceived:
		cmds = append(cmds,
			m.loadInfoCmd(),
			m.loadWalletBalanceCmd(),
			m.loadChannelsBalanceCmd(),
			m.loadChannelsCmd(),
			m.loadTransactionsCmd(),
			m.loadForwardingHistoryCmd(),
		)
	case events.WalletBalanceUpdated:
		cmds = append(cmds, m.loadInfoCmd(), m.loadWalletBalanceCmd(), m.loadTransactionsCmd())
	case events.ChannelBalanceUpdated:
		cmds = append(cmds, m.loadInfoCmd(), m.loadChannelsBalanceCmd(), m.loadChannelsCmd(), m.loadForwardingHistoryCmd(), m.loadPaymentsCmd())
	case events.ChannelPending, events.ChannelActive, events.ChannelInactive:
		cmds = append(cmds, m.loadInfoCmd(), m.loadChannelsBalanceCmd(), m.loadChannelsCmd(), m.loadForwardingHistoryCmd(), m.loadPaymentsCmd())
	case events.ChannelsUpdated:
		channels, ok := e.Data.([]*netmodels.Channel)
		if !ok {
			m.logger.Error("refresh channels failed: invalid event data")
			break
		}
		m.models.ApplyChannels(channels)
		cmds = append(cmds, m.loadChannelsBalanceCmd(), m.loadForwardingHistoryCmd())
	case events.InvoiceSettled:
		cmds = append(cmds, m.loadInfoCmd(), m.loadChannelsBalanceCmd(), m.loadChannelsCmd(), m.loadForwardingHistoryCmd())
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.models.RefreshReceived(e.Data)(ctx); err != nil {
			m.logger.Error("refresh received failed", logging.Error(err))
		}
	case events.PeerUpdated:
		cmds = append(cmds, m.loadInfoCmd(), m.loadForwardingHistoryCmd())
	case events.RoutingEventUpdated:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.models.RefreshRouting(e.Data)(ctx); err != nil {
			m.logger.Error("refresh routing failed", logging.Error(err))
		}
	case events.GraphUpdated:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.models.RefreshPolicies(e.Data)(ctx); err != nil {
			m.logger.Error("refresh policies failed", logging.Error(err))
		}
	case events.LoopSwapUpdated:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.models.RefreshLoopSwap(e.Data)(ctx); err != nil {
			m.logger.Error("refresh loop swap failed", logging.Error(err))
		}
	case events.LoopStateTick:
		if m.loopEnabled() {
			cmds = append(cmds,
				m.loadLoopInfoCmd(),
				m.loadLoopSwapsCmd(),
				m.loadLoopDepositsCmd())
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if !m.menuOpen && !m.inDetail && !m.settingsOpen && m.activeView == views.CHANNELS && m.views != nil && m.views.Channels != nil {
		ch := m.views.Channels
		if ch.EditingFilter && msg.String() != "ctrl+c" && msg.String() != "f10" {
			switch msg.String() {
			case "enter":
				ch.EditingFilter = false
			case "esc":
				ch.SetFilter("")
				ch.EditingFilter = false
			case "backspace", "ctrl+h":
				runes := []rune(ch.Filter)
				if len(runes) > 0 {
					ch.SetFilter(string(runes[:len(runes)-1]))
				}
			default:
				if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
					input := strings.Map(func(r rune) rune {
						if unicode.IsPrint(r) {
							return r
						}
						return -1
					}, string(msg.Runes))
					if msg.Type == tea.KeySpace {
						input = " "
					}
					ch.SetFilter(ch.Filter + input)
				}
			}
			return m, nil
		}
		switch msg.String() {
		case "/":
			ch.EditingFilter = true
			return m, nil
		case "esc":
			ch.SetFilter("")
			return m, nil
		}
	}
	// Quit keys.
	switch msg.String() {
	case "ctrl+c", "f10", "q":
		return m, tea.Quit
	}

	if msg.String() == "f9" || (msg.String() == "," && !m.settingsOpen) {
		m.beginSettingsEdit()
		return m, tea.Batch(m.ensurePulseTick(), m.ensureLoopRefreshTick())
	}

	if m.settingsOpen {
		return m.handleSettingsKey(msg)
	}

	if m.canEditForwardingWindow() {
		switch msg.String() {
		case "/", "w":
			m.beginSettingsEdit()
			return m, m.ensurePulseTick()
		}
	}

	if msg.Alt && msg.Type == tea.KeyRunes && len(msg.Runes) == 1 && msg.Runes[0] >= '1' && msg.Runes[0] <= '7' {
		if view := m.views.Menu.ViewAt(int(msg.Runes[0] - '1')); view != "" {
			m.activeView = view
			m.views.Menu.SetCurrent(view)
			m.menuOpen, m.inDetail = false, false
			return m, tea.Batch(tea.ClearScreen, m.refreshVisibleLoopCmd(), m.ensurePulseTick())
		}
		return m, nil
	}

	// Menu toggle.
	if msg.String() == "f2" || msg.String() == "m" {
		if m.menuOpen {
			if preview := m.views.Menu.Current(); preview != "" {
				m.activeView = preview
			}
			m.menuOpen = false
		} else {
			m.views.Menu.SetCurrent(m.activeView)
			m.inDetail = false
			m.menuOpen = true
		}
		return m, tea.Batch(
			tea.ClearScreen,
			m.ensurePulseTick(),
			m.refreshVisibleLoopCmd(),
		)
	}

	// If menu is open, handle menu navigation.
	if m.menuOpen {
		next, cmd := m.handleMenuKey(msg)
		return next, tea.Batch(cmd, m.ensurePulseTick(), m.refreshVisibleLoopCmd())
	}

	// If in detail view, handle detail navigation.
	if m.inDetail {
		next, cmd := m.handleDetailKey(msg)
		return next, tea.Batch(cmd, m.ensurePulseTick(), m.ensureLoopRefreshTick())
	}

	// Table view navigation.
	next, cmd := m.handleTableKey(msg)
	return next, tea.Batch(cmd, m.ensurePulseTick(), m.ensureLoopRefreshTick())
}

func (m *model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.cancelSettingsEdit()
		return m, nil
	case "enter":
		return m, m.applySettingsEdit()
	case "up", "k", "shift+tab":
		m.settingsCursor = (m.settingsCursor - 1 + settingsFieldCount) % settingsFieldCount
		m.settingsErr = ""
		return m, nil
	case "down", "j", "tab":
		m.settingsCursor = (m.settingsCursor + 1) % settingsFieldCount
		m.settingsErr = ""
		return m, nil
	case "backspace", "ctrl+h":
		value := []rune(m.currentSettingsInput())
		if len(value) > 0 {
			m.setCurrentSettingsInput(string(value[:len(value)-1]))
		}
		m.settingsErr = ""
		return m, nil
	}

	if msg.Type == tea.KeyRunes {
		for _, r := range msg.Runes {
			if m.acceptsSettingsRune(r) {
				m.setCurrentSettingsInput(m.currentSettingsInput() + string(r))
				m.settingsErr = ""
			}
		}
	}

	return m, nil
}

func (m *model) acceptsSettingsRune(r rune) bool {
	switch m.settingsCursor {
	case settingsFieldForwardingWindow:
		return strings.ContainsRune("-0123456789smhdwMy", r)
	case settingsFieldForwardingMaxEvents:
		return strings.ContainsRune("0123456789", r)
	case settingsFieldReceivedStartDate:
		return strings.ContainsRune("0123456789-", r)
	default:
		return false
	}
}

func (m *model) currentSettingsInput() string {
	switch m.settingsCursor {
	case settingsFieldForwardingWindow:
		return m.forwardingWindowInput
	case settingsFieldForwardingMaxEvents:
		return m.forwardingMaxEventsInput
	case settingsFieldReceivedStartDate:
		return m.receivedStartDateInput
	default:
		return ""
	}
}

func (m *model) setCurrentSettingsInput(value string) {
	switch m.settingsCursor {
	case settingsFieldForwardingWindow:
		m.forwardingWindowInput = value
	case settingsFieldForwardingMaxEvents:
		m.forwardingMaxEventsInput = value
	case settingsFieldReceivedStartDate:
		m.receivedStartDateInput = value
	}
}

func (m *model) handleMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.views.Menu.CursorUp()
	case "down", "j":
		m.views.Menu.CursorDown()
	case "enter", "esc":
		m.activeView = m.views.Menu.Current()
		m.menuOpen = false
		return m, tea.ClearScreen
	}
	return m, nil
}

func (m *model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc", "backspace", "ctrl+h":
		m.inDetail = false
	case "up", "k":
		switch m.activeView {
		case views.CHANNELS:
			m.views.Channel.ScrollUp()
		case views.TRANSACTIONS:
			m.views.Transaction.ScrollUp()
		case views.PAYMENTS:
			m.views.Payment.ScrollUp()
		case views.LOOP:
			m.views.LoopSwap.ScrollUp()
		}
	case "down", "j":
		switch m.activeView {
		case views.CHANNELS:
			m.views.Channel.ScrollDown()
		case views.TRANSACTIONS:
			m.views.Transaction.ScrollDown()
		case views.PAYMENTS:
			m.views.Payment.ScrollDown()
		case views.LOOP:
			m.views.LoopSwap.ScrollDown()
		}
	case "home", "g":
		if m.activeView == views.CHANNELS {
			m.views.Channel.ScrollHome()
		}
		if m.activeView == views.PAYMENTS {
			m.views.Payment.ScrollHome()
		}
		if m.activeView == views.LOOP {
			m.views.LoopSwap.ScrollHome()
		}
	case "c", "C":
		if m.activeView == views.CHANNELS {
			cur := m.models.Channels.Current()
			if cur != nil {
				return m, m.loadCurrentNodeCmd(cur.RemotePubKey)
			}
		}
	}
	return m, nil
}

func (m *model) handleTableKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	pageSize := max(1, m.mainHeight()-3)

	if m.activeView == views.RECEIVED && msg.String() == "r" {
		return m, m.loadReceivedCmd()
	}

	// LOOP-only keys (tab strip + numeric tab selectors) come first so they
	// don't get swallowed by generic cursor/sort handling below.
	if m.activeView == views.LOOP {
		switch msg.String() {
		case "tab":
			next := m.views.Loop.ActiveTab + 1
			if next > views.LoopTabDeposits {
				next = views.LoopTabSwaps
			}
			m.views.Loop.SetActiveTab(next)
			return m, nil
		case "shift+tab":
			next := m.views.Loop.ActiveTab - 1
			if next < views.LoopTabSwaps {
				next = views.LoopTabDeposits
			}
			m.views.Loop.SetActiveTab(next)
			return m, nil
		case "1":
			m.views.Loop.SetActiveTab(views.LoopTabSwaps)
			return m, nil
		case "2":
			m.views.Loop.SetActiveTab(views.LoopTabDeposits)
			return m, nil
		}
	}

	switch msg.String() {
	case "up", "k":
		m.cursorUp()
	case "down", "j":
		m.cursorDown()
	case "left", "h":
		m.columnLeft()
	case "right", "l":
		m.columnRight()
	case "home", "g":
		m.home()
	case "end", "G":
		m.end()
	case "pgdown":
		m.pageDown(pageSize)
	case "pgup":
		m.pageUp(pageSize)
	case "enter":
		m.onEnter()
		if m.activeView == views.CHANNELS {
			if cur := m.models.Channels.Current(); cur != nil {
				return m, m.loadCurrentNodeCmd(cur.RemotePubKey)
			}
		}
	case "a":
		m.sort(models.Asc)
	case "d":
		m.sort(models.Desc)
	case "c", "C":
		if m.activeView == views.CHANNELS {
			m.onEnter()
			cur := m.models.Channels.Current()
			if cur != nil {
				return m, m.loadCurrentNodeCmd(cur.RemotePubKey)
			}
		}
	}
	return m, nil
}

func (m *model) cursorDown() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.CursorDown()
	case views.TRANSACTIONS:
		m.views.Transactions.CursorDown()
	case views.ROUTING:
		m.views.Routing.CursorDown()
	case views.FWDINGHIST:
		m.views.FwdingHist.CursorDown()
	case views.RECEIVED:
		m.views.Received.CursorDown()
	case views.PAYMENTS:
		m.views.Payments.CursorDown()
	case views.LOOP:
		m.views.Loop.CursorDown()
	}
}

func (m *model) cursorUp() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.CursorUp()
	case views.TRANSACTIONS:
		m.views.Transactions.CursorUp()
	case views.ROUTING:
		m.views.Routing.CursorUp()
	case views.FWDINGHIST:
		m.views.FwdingHist.CursorUp()
	case views.RECEIVED:
		m.views.Received.CursorUp()
	case views.PAYMENTS:
		m.views.Payments.CursorUp()
	case views.LOOP:
		m.views.Loop.CursorUp()
	}
}

func (m *model) columnLeft() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.ColumnLeft()
	case views.TRANSACTIONS:
		m.views.Transactions.ColumnLeft()
	case views.ROUTING:
		m.views.Routing.ColumnLeft()
	case views.FWDINGHIST:
		m.views.FwdingHist.ColumnLeft()
	case views.RECEIVED:
		m.views.Received.ColumnLeft()
	case views.PAYMENTS:
		m.views.Payments.ColumnLeft()
	case views.LOOP:
		m.views.Loop.ColumnLeft()
	}
}

func (m *model) columnRight() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.ColumnRight()
	case views.TRANSACTIONS:
		m.views.Transactions.ColumnRight()
	case views.ROUTING:
		m.views.Routing.ColumnRight()
	case views.FWDINGHIST:
		m.views.FwdingHist.ColumnRight()
	case views.RECEIVED:
		m.views.Received.ColumnRight()
	case views.PAYMENTS:
		m.views.Payments.ColumnRight()
	case views.LOOP:
		m.views.Loop.ColumnRight()
	}
}

func (m *model) home() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.Home()
	case views.TRANSACTIONS:
		m.views.Transactions.Home()
	case views.ROUTING:
		m.views.Routing.Home()
	case views.FWDINGHIST:
		m.views.FwdingHist.Home()
	case views.RECEIVED:
		m.views.Received.Home()
	case views.PAYMENTS:
		m.views.Payments.Home()
	case views.LOOP:
		m.views.Loop.Home()
	}
}

func (m *model) end() {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.End()
	case views.TRANSACTIONS:
		m.views.Transactions.End()
	case views.ROUTING:
		m.views.Routing.End()
	case views.FWDINGHIST:
		m.views.FwdingHist.End()
	case views.RECEIVED:
		m.views.Received.End()
	case views.PAYMENTS:
		m.views.Payments.End()
	case views.LOOP:
		m.views.Loop.End()
	}
}

func (m *model) pageDown(ps int) {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.PageDown(ps)
	case views.TRANSACTIONS:
		m.views.Transactions.PageDown(ps)
	case views.ROUTING:
		m.views.Routing.PageDown(ps)
	case views.FWDINGHIST:
		m.views.FwdingHist.PageDown(ps)
	case views.RECEIVED:
		m.views.Received.PageDown(ps)
	case views.PAYMENTS:
		m.views.Payments.PageDown(ps)
	case views.LOOP:
		m.views.Loop.PageDown(ps)
	}
}

func (m *model) pageUp(ps int) {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.PageUp(ps)
	case views.TRANSACTIONS:
		m.views.Transactions.PageUp(ps)
	case views.ROUTING:
		m.views.Routing.PageUp(ps)
	case views.FWDINGHIST:
		m.views.FwdingHist.PageUp(ps)
	case views.RECEIVED:
		m.views.Received.PageUp(ps)
	case views.PAYMENTS:
		m.views.Payments.PageUp(ps)
	case views.LOOP:
		m.views.Loop.PageUp(ps)
	}
}

func (m *model) sort(order models.Order) {
	switch m.activeView {
	case views.CHANNELS:
		m.views.Channels.Sort("", order)
	case views.TRANSACTIONS:
		m.views.Transactions.Sort("", order)
	case views.ROUTING:
		m.views.Routing.Sort("", order)
	case views.FWDINGHIST:
		m.views.FwdingHist.Sort("", order)
	case views.RECEIVED:
		m.views.Received.Sort("", order)
	case views.PAYMENTS:
		m.views.Payments.Sort("", order)
	case views.LOOP:
		m.views.Loop.Sort("", order)
	}
}

func (m *model) onEnter() {
	switch m.activeView {
	case views.CHANNELS:
		idx := m.views.Channels.Index()
		m.models.Channels.SetCurrent(idx)
		if m.models.Channels.Current() == nil {
			return
		}
		m.views.Channel.Offset = 0
		m.inDetail = true
	case views.TRANSACTIONS:
		idx := m.views.Transactions.Index()
		m.models.Transactions.SetCurrent(idx)
		m.views.Transaction.Offset = 0
		m.inDetail = true
	case views.PAYMENTS:
		m.models.Payments.SetCurrent(m.views.Payments.Cursor)
		m.views.Payment.Offset = 0
		m.inDetail = true
	case views.LOOP:
		// Only the Swaps sub-tab has a detail view.
		if m.views.Loop.ActiveTab == views.LoopTabSwaps {
			m.models.LoopSwaps.SetCurrent(m.views.Loop.Index())
			m.views.LoopSwap.Offset = 0
			m.inDetail = true
		}
	}
}

// mainHeight returns the height available for the main content area.
func (m *model) mainHeight() int {
	m.syncSummaryState()
	return m.mainHeightForSummary(m.views.Summary.Render(m.renderWidth()))
}

func (m *model) mainHeightForSummary(summary string) int {
	summaryLines := strings.Count(summary, "\n") + 1
	// header(1) + blank(1) + summary.
	used := 1 + 1 + summaryLines
	h := m.height - used
	if h < 3 {
		h = 3
	}
	return h
}

// renderWidth keeps one terminal column free to prevent autowrap artifacts.
func (m *model) renderWidth() int {
	// Keep a right margin to absorb terminal/library width differences
	// (notably around emoji/wide glyphs) and avoid autowrap artifacts.
	w := m.width - 6
	if w < 1 {
		return 1
	}
	return w
}

func (m *model) View() string {
	if m.width == 0 || m.height == 0 {
		return "Loading..."
	}

	if m.startupActive {
		return m.renderStartupView()
	}

	renderW := m.renderWidth()
	m.views.Channels.SetPulseFrame(m.pulseFrame)
	m.syncSummaryState()

	// Header.
	header := m.views.Header.Render(renderW)

	// Summary.
	summary := m.views.Summary.Render(renderW)

	// Main area.
	mainH := m.mainHeightForSummary(summary)
	if mainH < 3 {
		mainH = 3
	}

	var mainContent string
	if m.inDetail {
		switch m.activeView {
		case views.CHANNELS:
			mainContent = m.views.Channel.Render(renderW, mainH)
		case views.TRANSACTIONS:
			mainContent = m.views.Transaction.Render(renderW, mainH)
		case views.PAYMENTS:
			mainContent = m.views.Payment.Render(renderW, mainH)
		case views.LOOP:
			mainContent = m.views.LoopSwap.Render(renderW, mainH)
		default:
			mainContent = m.renderActiveTable(renderW, mainH)
		}
	} else if m.menuOpen {
		menuWidth := 16
		if menuWidth >= renderW {
			menuWidth = renderW / 2
			if menuWidth < 1 {
				menuWidth = 1
			}
		}
		contentWidth := renderW - menuWidth
		if contentWidth < 1 {
			contentWidth = 1
		}
		menuStr := m.views.Menu.Render(menuWidth, mainH)
		contentStr := m.renderTable(m.currentTableView(), contentWidth, mainH)
		mainContent = lipgloss.JoinHorizontal(lipgloss.Top, menuStr, contentStr)
	} else {
		heading := views.DetailHeaderStyle.Render(m.views.Menu.Label(m.activeView))
		mainContent = heading + "\n" + m.renderTable(m.activeView, renderW, mainH-1)
	}

	result := header + "\n\n" + summary + "\n" + mainContent
	lines := strings.Split(result, "\n")
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], renderW, "")
		vis := lipgloss.Width(lines[i])
		if vis < renderW {
			lines[i] += strings.Repeat(" ", renderW-vis)
		}
	}

	// Clamp to terminal height to prevent scrolling past the header.
	if len(lines) > m.height {
		lines = lines[:m.height]
	}
	// Keep a stable full-screen frame so stale lines from previous renders
	// cannot remain visible when layout shape changes.
	for len(lines) < m.height {
		lines = append(lines, strings.Repeat(" ", renderW))
	}

	result = strings.Join(lines, "\n")
	if m.settingsOpen && m.views != nil && m.views.Summary != nil {
		result = overlayCentered(result, m.views.Summary.RenderSettingsModal(renderW), renderW, m.height)
	}

	return result
}

func (m *model) shouldAnimate() bool {
	if m.forwardingHistLoading {
		return true
	}
	if m.inDetail {
		return false
	}
	return m.currentTableView() == views.CHANNELS && m.views.Channels.HasAnimatedAlerts()
}

func (m *model) ensurePulseTick() tea.Cmd {
	if m.pulseActive || !m.shouldAnimate() {
		return nil
	}
	m.pulseActive = true
	return pulseTickCmd()
}

func (m *model) loopViewVisible() bool {
	if !m.loopEnabled() {
		return false
	}
	if m.activeView == views.LOOP {
		return true
	}
	return m.menuOpen && !m.inDetail &&
		m.views != nil && m.views.Menu != nil &&
		m.views.Menu.Current() == views.LOOP
}

func (m *model) ensureLoopRefreshTick() tea.Cmd {
	if m.loopRefreshActive || !m.loopViewVisible() {
		return nil
	}
	m.loopRefreshActive = true
	return loopViewRefreshTickCmd()
}

func (m *model) refreshVisibleLoopCmd() tea.Cmd {
	if !m.loopViewVisible() {
		return nil
	}
	return tea.Batch(
		m.loadLoopInfoCmd(),
		m.loadLoopSwapsCmd(),
		m.loadLoopDepositsCmd(),
		m.ensureLoopRefreshTick(),
	)
}

func (m *model) loadInfoCmd() tea.Cmd {
	if m.infoLoading {
		return nil
	}
	m.infoLoading = true
	return loadInfoCmd(m.app.Network)
}

func (m *model) loadWalletBalanceCmd() tea.Cmd {
	if m.walletBalanceLoading {
		return nil
	}
	m.walletBalanceLoading = true
	return loadWalletBalanceCmd(m.app.Network)
}

func (m *model) loadChannelsBalanceCmd() tea.Cmd {
	if m.channelsBalanceLoading {
		return nil
	}
	m.channelsBalanceLoading = true
	return loadChannelsBalanceCmd(m.app.Network)
}

func (m *model) loadTransactionsCmd() tea.Cmd {
	if m.transactionsLoading {
		return nil
	}
	m.transactionsLoading = true
	return loadTransactionsCmd(m.app.Network)
}

func (m *model) loadForwardingHistoryCmd() tea.Cmd {
	if m.forwardingHistLoading {
		return nil
	}
	m.forwardingHistLoading = true
	return loadForwardingHistoryCmd(m.app.Network, m.models.FwdingHist.StartTime, m.models.FwdingHist.MaxNumEvents)
}

func (m *model) loadReceivedCmd() tea.Cmd {
	if m.receivedLoading {
		return nil
	}
	m.receivedLoading = true
	m.models.Received.Status = "Loading invoice history…"
	return loadReceivedCmd(m.app.Network, m.receivedOffset, m.models.Received.StartDateUnix)
}

func (m *model) loadPaymentsCmd() tea.Cmd {
	if m.paymentsLoading {
		return nil
	}
	m.paymentsLoading = true
	return loadPaymentsCmd(m.app.Network, m.logger)
}

func (m *model) loadLoopInfoCmd() tea.Cmd {
	if !m.loopEnabled() || m.loopInfoLoading {
		return nil
	}
	m.loopInfoLoading = true
	return loadLoopInfoCmd(m.app.Network)
}

func (m *model) loadLoopSwapsCmd() tea.Cmd {
	if !m.loopEnabled() || m.loopSwapsLoading {
		return nil
	}
	m.loopSwapsLoading = true
	return loadLoopSwapsCmd(m.app.Network)
}

func (m *model) loadLoopDepositsCmd() tea.Cmd {
	if !m.loopEnabled() || m.loopDepositsLoading {
		return nil
	}
	m.loopDepositsLoading = true
	return loadLoopDepositsCmd(m.app.Network)
}

func (m *model) loadChannelsCmd() tea.Cmd {
	if m.channelsLoading {
		return nil
	}
	var blockHeight uint32
	if m.models.Info != nil && m.models.Info.Info != nil {
		blockHeight = m.models.Info.BlockHeight
	}
	m.channelsLoading = true
	return loadChannelsCmd(m.app.Network, m.logger, blockHeight, m.channelSnapshot())
}

func (m *model) loadCurrentNodeCmd(pubkey string) tea.Cmd {
	if pubkey == "" {
		m.views.Channel.LookupStatus = "Peer information unavailable"
		return nil
	}
	m.views.Channel.LookupStatus = "Loading peer policy counts…"
	if m.currentNodeLoading {
		return nil
	}
	m.currentNodeLoading = true
	return loadCurrentNodeCmd(m.app.Network, pubkey)
}

func (m *model) channelSnapshot() map[string]channelSnapshot {
	snapshot := make(map[string]channelSnapshot, m.models.Channels.Len())
	for _, ch := range m.models.Channels.List() {
		snapshot[ch.ChannelPoint] = channelSnapshot{
			hasNode:         ch.Node != nil,
			updatesCount:    ch.UpdatesCount,
			hasLastUpdate:   ch.LastUpdate != nil,
			hasLocalPolicy:  ch.LocalPolicy != nil,
			hasRemotePolicy: ch.RemotePolicy != nil,
		}
	}
	return snapshot
}

func (m *model) refreshChannelAgesIfNeeded() tea.Cmd {
	if m.channelsLoading || m.models.Info == nil || m.models.Info.Info == nil {
		return nil
	}
	for _, ch := range m.models.Channels.List() {
		if ch.ID > 0 && ch.Age == 0 {
			return m.loadChannelsCmd()
		}
	}
	return nil
}

func (m *model) startInitialLoad() {
	m.startupActive = true
	m.startupFinishing = false
	labels := m.activeStartupTaskLabels()
	m.startupTasks = make(map[string]bool, len(labels))
	for _, task := range labels {
		m.startupTasks[task.key] = true
	}
}

func (m *model) finishStartupTask(key string) {
	if !m.startupActive || m.startupTasks == nil {
		return
	}
	delete(m.startupTasks, key)
	if len(m.startupTasks) > 0 {
		m.startupWaiting = ""
	}
	if len(m.startupTasks) == 0 && !m.hasStartupLoadsInFlight() {
		m.startupFinishing = true
	}
}

func (m *model) hasStartupLoadsInFlight() bool {
	return m.infoLoading ||
		m.walletBalanceLoading ||
		m.channelsBalanceLoading ||
		m.transactionsLoading ||
		m.forwardingHistLoading ||
		m.channelsLoading ||
		m.paymentsLoading ||
		m.loopInfoLoading ||
		m.loopSwapsLoading ||
		m.loopDepositsLoading
}

func (m *model) completeStartupCmdIfReady() tea.Cmd {
	if !m.startupFinishing || m.hasStartupLoadsInFlight() || len(m.startupTasks) != 0 {
		return nil
	}
	return startupCompleteCmd()
}

func (m *model) startupRetryTaskCmd(task string) tea.Cmd {
	switch task {
	case "info":
		return m.loadInfoCmd()
	case "wallet":
		return m.loadWalletBalanceCmd()
	case "channels_balance":
		return m.loadChannelsBalanceCmd()
	case "transactions":
		return m.loadTransactionsCmd()
	case "forwarding":
		return m.loadForwardingHistoryCmd()
	case "payments":
		return m.loadPaymentsCmd()
	case "channels":
		return m.loadChannelsCmd()
	default:
		// Loop tasks are not retried here; on failure the LoopStateTick
		// ticker (~9s) drives the next attempt so startup stays
		// non-blocking when loopd is unreachable.
		return nil
	}
}

func (m *model) renderStartupView() string {
	renderW := m.renderWidth()
	progressW := renderW / 2
	if progressW < 16 {
		progressW = 16
	}
	if progressW > 40 {
		progressW = 40
	}
	titleStyle := lipgloss.NewStyle().
		Background(lipgloss.Color("#120c2c")).
		Foreground(lipgloss.Color("#ffffff")).
		Bold(true)
	sectionStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#a78bfa")).
		Bold(true)
	labelStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#6366f1"))
	doneStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#22c55e"))
	pendingStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#333333"))

	labels := m.activeStartupTaskLabels()
	total := len(labels)
	remaining := len(m.startupTasks)
	completed := total - remaining
	filled := 0
	if total > 0 {
		filled = progressW * completed / total
	}

	var bar strings.Builder
	for i := 0; i < progressW; i++ {
		if i < filled {
			bar.WriteString(doneStyle.Render("\u2588"))
		} else {
			bar.WriteString(pendingStyle.Render("\u2591"))
		}
	}

	waiting := "Finalizing"
	if m.startupWaiting != "" {
		waiting = m.startupWaiting
	} else {
		for _, task := range labels {
			if m.startupTasks[task.key] {
				waiting = task.label
				break
			}
		}
	}

	var body []string
	body = append(body, titleStyle.Align(lipgloss.Center).Width(renderW).Render(" Starting lntop "))
	body = append(body, "")
	body = append(body, lipgloss.NewStyle().Align(lipgloss.Center).Width(renderW).Render(sectionStyle.Render(" Initial Load ")))
	body = append(body, lipgloss.NewStyle().Align(lipgloss.Center).Width(renderW).Render(
		fmt.Sprintf("%s %d/%d", labelStyle.Render("Completed:"), completed, total),
	))
	body = append(body, lipgloss.NewStyle().Align(lipgloss.Center).Width(renderW).Render(
		fmt.Sprintf("%s %s", labelStyle.Render("Waiting for:"), waiting),
	))
	body = append(body, lipgloss.NewStyle().Align(lipgloss.Center).Width(renderW).Render(fmt.Sprintf("[%s]", bar.String())))

	for _, task := range labels {
		status := pendingStyle.Render("\u25cb")
		if !m.startupTasks[task.key] {
			status = doneStyle.Render("\u25cf")
		}
		body = append(body, lipgloss.NewStyle().Align(lipgloss.Center).Width(renderW).Render(
			fmt.Sprintf("%s %s", status, task.label),
		))
	}

	topPad := 0
	if m.height > len(body) {
		topPad = (m.height - len(body)) / 2
	}
	lines := make([]string, 0, m.height)
	for i := 0; i < topPad; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, body...)
	for len(lines) < m.height {
		lines = append(lines, "")
	}

	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], renderW, "")
		vis := lipgloss.Width(lines[i])
		if vis < renderW {
			lines[i] += strings.Repeat(" ", renderW-vis)
		}
	}

	return strings.Join(lines, "\n")
}

func (m *model) activeStartupTaskLabels() []struct {
	key   string
	label string
} {
	labels := append([]struct {
		key   string
		label string
	}{}, startupTaskLabels...)
	if m.loopEnabled() || m.hasStartupLoopTask() {
		labels = append(labels, startupLoopTaskLabels...)
	}
	return labels
}

func (m *model) hasStartupLoopTask() bool {
	for _, task := range startupLoopTaskLabels {
		if m.startupTasks[task.key] {
			return true
		}
	}
	return false
}

func (m *model) currentTableView() string {
	if m.menuOpen {
		if preview := m.views.Menu.Current(); preview != "" {
			return preview
		}
	}
	return m.activeView
}

func (m *model) renderActiveTable(width, height int) string {
	return m.renderTable(m.activeView, width, height)
}

func (m *model) renderTable(viewName string, width, height int) string {
	switch viewName {
	case views.CHANNELS:
		return m.views.Channels.Render(width, height)
	case views.TRANSACTIONS:
		return m.views.Transactions.Render(width, height)
	case views.ROUTING:
		return m.views.Routing.Render(width, height)
	case views.FWDINGHIST:
		return m.views.FwdingHist.Render(width, height)
	case views.RECEIVED:
		return m.views.Received.Render(width, height)
	case views.PAYMENTS:
		return m.views.Payments.Render(width, height)
	case views.LOOP:
		return m.views.Loop.Render(width, height)
	}
	return ""
}

func (m *model) syncSummaryState() {
	if m.views == nil {
		return
	}
	if m.views.Summary != nil {
		m.views.Summary.SetPulseFrame(m.pulseFrame)
		m.views.Summary.SetSettingsState(
			m.forwardingHistLoading,
			views.SettingsModalState{
				Open:                     m.settingsOpen,
				Cursor:                   m.settingsCursor,
				Error:                    m.settingsErr,
				ForwardingWindowInput:    m.forwardingWindowInput,
				ForwardingMaxEventsInput: m.forwardingMaxEventsInput,
				ReceivedStartDateInput:   m.receivedStartDateInput,
			},
		)
	}
}

func (m *model) canEditForwardingWindow() bool {
	return !m.menuOpen && !m.inDetail && m.activeView == views.FWDINGHIST
}

func (m *model) beginSettingsEdit() {
	m.settingsOpen = true
	m.settingsCursor = settingsFieldForwardingWindow
	m.forwardingWindowInput = m.models.FwdingHist.StartTime
	m.forwardingMaxEventsInput = strconv.FormatUint(uint64(m.models.FwdingHist.MaxNumEvents), 10)
	if m.models.FwdingHist.MaxNumEvents == 0 {
		m.forwardingMaxEventsInput = ""
	}
	m.receivedStartDateInput = m.currentReceivedStartDateInput()
	m.settingsErr = ""
}

func (m *model) cancelSettingsEdit() {
	m.settingsOpen = false
	m.forwardingWindowInput = m.models.FwdingHist.StartTime
	m.forwardingMaxEventsInput = ""
	m.receivedStartDateInput = ""
	m.settingsErr = ""
}

func (m *model) applySettingsEdit() tea.Cmd {
	nextWindow := strings.TrimSpace(m.forwardingWindowInput)
	if !forwardingWindowRE.MatchString(nextWindow) {
		m.settingsCursor = settingsFieldForwardingWindow
		m.settingsErr = "Forwarding window: use -1d/-1w/-1y"
		return nil
	}

	nextMaxInput := strings.TrimSpace(m.forwardingMaxEventsInput)
	var nextMax uint32
	if nextMaxInput != "" {
		parsed, err := strconv.ParseUint(nextMaxInput, 10, 32)
		if err != nil {
			m.settingsCursor = settingsFieldForwardingMaxEvents
			m.settingsErr = "Forwarding max events: use a whole number"
			return nil
		}
		nextMax = uint32(parsed)
	}

	nextReceivedInput := strings.TrimSpace(m.receivedStartDateInput)
	nextReceivedStart, err := parseReceivedStartDate(nextReceivedInput)
	if err != nil {
		m.settingsCursor = settingsFieldReceivedStartDate
		m.settingsErr = "Received start date: use YYYY-MM-DD"
		return nil
	}

	var cmds []tea.Cmd
	if nextWindow != m.models.FwdingHist.StartTime || nextMax != m.models.FwdingHist.MaxNumEvents {
		m.models.FwdingHist.StartTime = nextWindow
		m.models.FwdingHist.MaxNumEvents = nextMax
		cmds = append(cmds, m.loadForwardingHistoryCmd(), m.ensurePulseTick())
	}
	if nextReceivedStart != m.models.Received.StartDateUnix {
		m.models.Received.Reset(nextReceivedStart)
		m.receivedOffset = 0
		cmds = append(cmds, m.loadReceivedCmd())
	}

	m.settingsOpen = false
	m.forwardingWindowInput = nextWindow
	m.forwardingMaxEventsInput = nextMaxInput
	m.receivedStartDateInput = nextReceivedInput
	m.settingsErr = ""

	return tea.Batch(cmds...)
}

func (m *model) currentReceivedStartDateInput() string {
	if m.models == nil || m.models.Received == nil || m.models.Received.StartDateUnix == 0 {
		return ""
	}
	return time.Unix(m.models.Received.StartDateUnix, 0).In(time.Local).Format("2006-01-02")
}

func parseReceivedStartDate(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	if !settingsDateRE.MatchString(value) {
		return 0, fmt.Errorf("invalid date format")
	}

	t, err := time.ParseInLocation("2006-01-02", value, time.Local)
	if err != nil {
		return 0, err
	}

	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local).Unix(), nil
}

func overlayCentered(base string, overlay string, width, height int) string {
	if overlay == "" || width <= 0 || height <= 0 {
		return base
	}

	baseLines := strings.Split(base, "\n")
	for len(baseLines) < height {
		baseLines = append(baseLines, strings.Repeat(" ", width))
	}

	overlayLines := strings.Split(overlay, "\n")
	overlayWidth := 0
	for _, line := range overlayLines {
		if w := lipgloss.Width(line); w > overlayWidth {
			overlayWidth = w
		}
	}

	startY := max(0, (height-len(overlayLines))/2)
	startX := max(0, (width-overlayWidth)/2)
	for i, line := range overlayLines {
		row := startY + i
		if row >= len(baseLines) {
			break
		}

		left := ansi.Truncate(baseLines[row], startX, "")
		if vis := lipgloss.Width(left); vis < startX {
			left += strings.Repeat(" ", startX-vis)
		}

		merged := ansi.Truncate(left+line, width, "")
		if vis := lipgloss.Width(merged); vis < width {
			merged += strings.Repeat(" ", width-vis)
		}
		baseLines[row] = merged
	}

	if len(baseLines) > height {
		baseLines = baseLines[:height]
	}

	return strings.Join(baseLines, "\n")
}

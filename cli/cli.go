package cli

import (
	"context"
	"os"
	"os/signal"

	cli "gopkg.in/urfave/cli.v2"

	"github.com/hieblmi/lntop/app"
	"github.com/hieblmi/lntop/config"
	"github.com/hieblmi/lntop/events"
	"github.com/hieblmi/lntop/pubsub"
	"github.com/hieblmi/lntop/ui"
)

// New creates a new cli app.
func New(version string) *cli.App {
	cli.VersionFlag = &cli.BoolFlag{
		Name: "version", Aliases: []string{},
		Usage: "print the version",
	}

	return &cli.App{
		Name:                  "lntop",
		Version:               version,
		Usage:                 "LN channels viewer",
		EnableShellCompletion: true,
		Action:                run,
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "config",
				Aliases: []string{"c"},
				Usage:   "path to config file",
			},
		},
		Commands: []*cli.Command{
			{
				Name:    "pubsub",
				Aliases: []string{""},
				Usage:   "run the pubsub only",
				Action:  pubsubRun,
			},
		},
	}
}

func run(c *cli.Context) error {
	return runSubscriber(c, true)
}

func pubsubRun(c *cli.Context) error {
	return runSubscriber(c, false)
}

func runSubscriber(c *cli.Context, interactive bool) error {
	cfg, err := config.Load(c.String("config"))
	if err != nil {
		return err
	}

	app, err := app.New(cfg)
	if err != nil {
		return err
	}

	journal, err := pubsub.OpenRoutingLog(cfg.RoutingLog)
	if err != nil {
		return err
	}
	if journal != nil {
		defer journal.Close()
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	stream := make(chan *events.Event)
	ps := pubsub.New(app.Logger, app.Network)
	ps.RoutingLog = journal
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer close(stream)
		ps.Run(ctx, stream)
	}()
	if interactive {
		err = ui.Run(ctx, app, stream)
		cancel()
	} else {
		for range stream {
		}
	}
	<-done
	return err
}

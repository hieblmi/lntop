## Docker

Run these commands from the `docker/` directory of the checkout:

```sh
./build.sh
./lntop.sh
```

The wrapper uses credentials in `~/.lnd` by default. To launch the container as
`lntop` from any directory, add an alias with the absolute path to the wrapper
to your `~/.bashrc` or `~/.zshrc`. Replace the example path with your checkout:

```sh
alias lntop='/absolute/path/to/lntop/docker/lntop.sh'
```

For a nonstandard LND data directory, add `export LND_HOME=/path/to/lnd` to
the same shell startup file. For a remote node, set `TLS_CERT_FILE`,
`MACAROON_FILE` and `LND_GRPC_HOST` there. Open a new shell to use the alias.

On first launch the wrapper's data volume gets a host-editable template at
`docker/_volumes/lntop-data/config-template.toml`. Edit that file to persist
settings. Every launch expands environment references such as `$LND_GRPC_HOST`
in the saved template and writes `config.toml` next to it.
Set `LNTOP_HOME` to use a different data directory.

To see `lntop` logs, you can tail them in another terminal session via:
```sh
./logs.sh -f
```

To start from scratch:
```sh
./clean.sh
./build.sh --no-cache
```
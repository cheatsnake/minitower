# minitower

**minitower** is a TUI app that helps you secure your Linux servers.

The program includes a ready-made checklist that covers the basic security aspects of a typical VPS, with step-by-step guidance on how to fix each issue. Inside you will also find several modules for monitoring and managing the system:

- SSH login monitoring
- System and package update management
- Port and firewall status monitoring
- User management
- fail2ban jails management
- Monitoring of critical journalctl logs
- systemd services management

## Requirements

Server on **Ubuntu 22.04+** or **Debian 12+**.

> Operation on other systems is not guaranteed due to the specifics of certain commands depending on the distribution.

## Installation

You can install the program by running the automatic install script:

```sh
curl -fsSL https://raw.githubusercontent.com/cheatsnake/minitower/master/scripts/install.sh | bash
```

The script installs the latest release. Use `--version` to install a
specific release:

```sh
curl -fsSL https://raw.githubusercontent.com/cheatsnake/minitower/master/scripts/install.sh | bash -s -- --version v0.1.0
```

Or build it from source (Go 1.27+ required):

```sh
git clone https://github.com/cheatsnake/minitower.git
cd minitower
make build && ./bin/minitower
```

## Bugs and issues

If you find a bug or have a suggestion, please [open an issue](https://github.com/cheatsnake/minitower/issues).

## Contributions

Pull requests are welcome:

1. Fork the repository and create a new branch.
2. Make your changes.
3. Verify with `make fmt lint test build`.
4. Open a pull request.

Please keep user-facing text in simple English.

## License

Distributed under the [MIT License](LICENSE).

# fuckgo

An actively extensible replacement for `thefuck`. Run `fuck` immediately after a failed command. fuckgo finds a likely correction locally and runs it in your current shell.

## Install

### Fedora

Install from the [nythal/mango COPR repository](https://copr.fedorainfracloud.org/coprs/nythal/mango/):

```sh
sudo dnf copr enable nythal/mango
sudo dnf install fuckgo
```

Update it through DNF like any other package:

```sh
sudo dnf upgrade
```

### Other platforms

If a package isn't available for your distribution, install with Go:

```sh
go install github.com/xNythal/fuckgo@latest
```

Make sure Go's install directory (usually `$(go env GOPATH)/bin`) is in your `PATH`.

## Zsh integration

Add the initialization to `~/.zshrc`:

```sh
echo 'eval "$(fuckgo --shell-init zsh)"' >> ~/.zshrc
```

Then reload zsh:

```sh
source ~/.zshrc
```

## Use

Run `fuck` immediately after a failed command:

```sh
gti status
fuck
```

The included shell integration is for zsh.

## Context-aware correction

Correction is fully local. fuckgo scans executable commands in `PATH`, examines file and directory arguments relative to the current working directory, and ranks candidates using edit distance. It replaces only the highest-scoring candidate; unknown failures are refused rather than guessed.

## Safety

Normal corrections execute instantly. Commands containing `sudo` or high-risk operations such as recursive removal, disk formatting, hard resets, and database destruction require confirmation.

Only a single `y` or `Y` accepts a risky command. Full words such as `yes` are rejected, and pressing Enter defaults to rejecting it. Rejected commands and cases where no safe correction is found are shown in red.

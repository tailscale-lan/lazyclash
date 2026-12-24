# lazyclash

A terminal client for [Mihomo](https://github.com/MetaCubeX/mihomo) on Linux x86_64 and ARM64.

```sh
npm install -g lazyclash
lazyclash
```

npm installs the matching Linux binary from the [GitHub Release](https://github.com/tailscale-lan/lazyclash/releases) through a version-pinned optional dependency.
Architecture selection works with installation scripts disabled. If optional dependencies are disabled, run
`npm install -g lazyclash --include=optional`.

If you already installed lazyclash with Homebrew or the shell installer, remove that copy before switching to npm.
Global installs check for conflicts when npm allows install scripts. The interactive launcher also checks at startup.

On first launch, follow the prompts to install the core and import your subscription.

Update with `npm install -g lazyclash@latest`. Remove the client with `npm uninstall -g lazyclash`.
Removing the client preserves your data.

[Get started](https://lazyclash.pages.dev/en/guide/start/) · [快速开始](https://lazyclash.pages.dev/guide/start/)

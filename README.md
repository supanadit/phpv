<div align="center">

![phpv](assets/logo.png)

# phpv

**The PHP version manager that just works.**

Install any PHP version with one command — no PPAs, no Homebrew taps, no hunting for missing libraries.

[![Release](https://img.shields.io/github/v/release/supanadit/phpv)](https://github.com/supanadit/phpv/releases)
[![License](https://img.shields.io/github/license/supanadit/phpv)](LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/supanadit/phpv)](go.mod)
![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows%20(beta)-blue)

</div>

```bash
phpv install 8.4      # get PHP 8.4 with 25 common extensions
phpv use 8.4          # switch to it
php -v                # done
```

---

## Why phpv?

- **Works out of the box.** One command gives you a PHP that's ready to use, with the extensions most projects need (curl, gd, intl, mbstring, openssl, pdo_mysql, zip, …).
- **Every version, even old ones.** Runs PHP 8.x, 7.x and 5.x side by side. phpv patches older versions so they still build on modern systems.
- **Handles the dependencies for you.** On Linux and macOS, phpv finds the libraries PHP needs, uses the ones you already have, and builds the rest from source.
- **Switching is easy.** Pick a version per terminal, per project (`.php-version`), or globally.
- **Extensions and tools in one place.** Add `xdebug`, `redis` or `gd`, or install Composer and WP-CLI, with a single command for the active PHP version.
- **Versions stay separate.** Each PHP version has its own extensions, PHAR tools and Composer globals, so switching never breaks another project.

---

## Install

**Linux / macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/supanadit/phpv/main/install.sh | bash
```

**Windows** (PowerShell) — ![beta](https://img.shields.io/badge/-BETA-orange)

```powershell
irm https://raw.githubusercontent.com/supanadit/phpv/main/install.ps1 | iex
```

Then open a new terminal and run `phpv install 8.4`.

> [!NOTE]
> **Windows support is in beta.** By default, phpv installs official prebuilt PHP builds from [windows.php.net](https://windows.php.net). Pass `--from-source` to compile PHP from source with MSVC (including runtime source patches via phpv's built-in patch engine); `--compiler` and dependency-library source builds apply only to Linux and macOS. Please [report any issues](https://github.com/supanadit/phpv/issues).

<details>
<summary><b>Other ways to install</b></summary>

**Install a specific version**

```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/supanadit/phpv/main/install.sh | INSTALL_VERSION=0.11.0 bash
```

```powershell
# Windows
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/supanadit/phpv/main/install.ps1))) -Version 0.11.0
```

**Manual download.** Download the binary for your OS and architecture from [Releases](https://github.com/supanadit/phpv/releases) and put it on your `PATH`.

**Build from source** (needs Go)

```bash
git clone https://github.com/supanadit/phpv.git
cd phpv && go build -o phpv ./app/main.go
```

On Windows, run `.\install.ps1 -FromLocal` inside the cloned repo to build and install in one step.

**What the installers do**

| | Linux / macOS | Windows |
| --- | --- | --- |
| Binary | `~/.phpv/bin/phpv` | `%USERPROFILE%\.phpv\bin\phpv.exe` |
| PATH | via `phpv init` in your shell config | added to the user `PATH` |
| Shell setup | `.bashrc`, `.zshrc` or `config.fish` | PowerShell profile |

If PowerShell refuses to run scripts, run `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` first.

</details>

---

## Usage

### Manage PHP versions

```bash
phpv install 8.4              # install
phpv use 8.3                  # switch for this terminal only
phpv use 8.3 --global         # switch everywhere
phpv use system               # go back to the system PHP
phpv versions                 # list installed versions
phpv uninstall 8.3            # remove
```

**Per-project versions:** add a `.php-version` file and phpv switches automatically when you `cd` into the folder.

```bash
echo "8.2" > .php-version
```

### Add extensions

```bash
phpv extension add xdebug redis       # from PECL, picks a release compatible with your PHP version
phpv extension add gd pdo_pgsql       # bundled with PHP
phpv extension add xdebug --ini xdebug.mode=debug
phpv extension list
phpv extension remove xdebug
```

phpv checks that the extension actually loads before it reports success. If it needs a system library (such as `libpq-dev` for `pdo_pgsql`), phpv tells you which package to install.

### Composer and other tools

```bash
phpv phar install composer            # also: pie, wp-cli, phpunit
phpv phar update composer
phpv phar list

composer global require laravel/installer
laravel new blog                      # global binaries just work
```

Each PHP version keeps its own Composer home, so global packages never conflict between versions.

### Troubleshoot

```bash
phpv doctor                   # is my system ready?
phpv doctor 8.4               # check the extensions for a version
phpv install 8.4 --verbose    # see the full build output
```

### Share a build

```bash
phpv share 8.4                          # export as a portable .tar.gz
phpv install 8.4 --from bundle.tar.gz   # install it on another machine
```

---

## Platform support

| Platform | Status | How PHP is installed |
| --- | --- | --- |
| Linux (amd64, arm64) | ✅ Stable | Built from source, uses system libraries when possible |
| macOS (Intel, Apple Silicon) | ✅ Stable | Built from source, uses system libraries when possible |
| Windows (x64; arm64 runs x64 builds) | 🧪 **Beta** | Official prebuilt binaries from windows.php.net (or MSVC source build with `--from-source`) |

## Supported PHP versions

| PHP | Default extensions | Status |
| --- | --- | --- |
| 8.x, 7.x | 25 | ✅ Stable |
| 5.6 | 24 (no `opcache`) | ✅ Stable |
| 5.2 – 5.5 | 23 (no `opcache`, `json`) | ✅ Stable |
| 5.0 – 5.1 | 23 | 🧪 Experimental |
| 4.x | none (choose with `--ext`) | 🧪 Experimental |

<details>
<summary><b>Default extensions</b></summary>

`bcmath` `curl` `dom` `fileinfo` `filter` `gd` `iconv` `intl` `json` `mbstring` `openssl` `opcache` `pdo` `pdo_mysql` `pdo_sqlite` `phar` `session` `simplexml` `sqlite3` `tokenizer` `xml` `xmlreader` `xmlwriter` `zip` `zlib`

Use `--ext a,b,c` to build exactly the extensions you list, or `--minimal` for a bare CLI build.

</details>

---

## Advanced

<details>
<summary><b>Install flags</b></summary>

| Flag | Description |
| --- | --- |
| `--ext <list>` | Comma-separated extension list (replaces the defaults) |
| `--minimal` | Bare build (`--disable-all --enable-cli`) |
| `--jobs <n>` | Number of parallel `make` jobs |
| `--compiler <name>` | `gcc`, `clang` or `zig` (default depends on platform) |
| `--fresh` | Rebuild from a clean prefix, keep the downloaded source |
| `--clean` | Delete the prefix, source and build state |
| `--force` | Reinstall even if already installed |
| `--static` | Fully static build |
| `--auto-deps` | Install missing system dependencies automatically |
| `--no-system` | Build every dependency from source, ignore system packages |
| `--from <bundle>` | Install from a bundle created by `phpv share` |
| `--from-source` | Compile PHP from source on Windows using MSVC and `php-sdk-binary-tools` |
| `--thread-safety <nts\|ts>` | Thread-safety mode on Windows (`nts` or `ts`, default `nts`) |
| `--dry-run` | Show what would happen without doing it |
| `--verbose` | Show the full build output |

</details>

<details>
<summary><b>Compilers (Linux / macOS)</b></summary>

phpv builds the dependencies, PHP and its extensions with one toolchain.

| Compiler | Notes |
| --- | --- |
| `gcc` | Default on Linux |
| `clang` | Default on macOS |
| `zig` | Ships its own headers and libc, so old PHP (4.x, 5.x, 7.x) still compiles on modern distros |

```bash
phpv install 7.4 --compiler zig     # once
phpv config set compiler zig        # always
```

</details>

<details>
<summary><b>How dependencies are resolved</b></summary>

phpv works out which library versions each extension needs (for example OpenSSL, libxml2, curl, zlib, oniguruma and ICU) for the PHP version you're installing. Libraries already on your system are used if they meet the version requirements. Anything missing is downloaded and built once, then shared by every PHP version that needs the same version. For example, PHP 7.4 automatically gets OpenSSL 1.1.1w.

</details>

<details>
<summary><b>How patching works</b></summary>

Old PHP releases often don't compile with modern toolchains, so phpv applies source patches before building.

- Patches live in the [`patches/`](patches/) directory of this repo and are synced to `$PHPV_ROOT/patches/` when you install. Only changed files are downloaded.
- Because they sync at runtime, **an older phpv binary still gets new patches** without an update.
- Patches apply with system `patch` when available on Linux/macOS, or phpv's built-in Go patch engine on Windows (`--from-source`) and patch-less systems. Set `platforms` in `flags.yaml` to scope OS-specific patches.
- Add your own overrides in `$PHPV_ROOT/patches-local/` (same layout). Syncing never touches them.
- If a patch fails, the build stops and names the patch file. If you're offline and haven't synced patches yet, phpv builds without patches and shows a warning.

```bash
phpv patch update             # sync now
phpv patch status             # current revision and whether an update is available
phpv patch list php 8.0.30    # patches that would apply
```

**Contributing a patch:** add `patches/<package>/<range>/NNN-slug.patch` (ranges look like `8.0.0-8.1.0`, `6.0.0+`, `8.0.30` or `any`) and open a PR. CI checks it against representative versions. Once it's merged, every phpv user gets it on their next install.

</details>

<details>
<summary><b>Composer isolation</b></summary>

When you run Composer through phpv, `COMPOSER_HOME` points to `$PHPV_ROOT/packages/php/<version>/composer/`, unless you've set it yourself. Global vendor binaries become phpv shims, so they always run on the right PHP version. Shims are refreshed automatically after `composer global …`.

Packages installed in the old shared `~/.config/composer` aren't migrated. Run `composer global require <package>` again for each PHP version that needs them.

</details>

<details>
<summary><b>All commands</b></summary>

| Command | Description |
| --- | --- |
| `phpv install <ver>` | Install a PHP version |
| `phpv rebuild <ver>` | Rebuild with different extensions (keeps dependencies) |
| `phpv uninstall <ver>` | Remove a PHP version |
| `phpv use <ver>` | Switch for the current shell (`--global` for everywhere) |
| `phpv default <ver>` | Set the global default |
| `phpv versions` | List installed versions |
| `phpv which` | Path to the active PHP binary |
| `phpv init <shell>` | Shell integration (bash, zsh, fish, pwsh, ksh) |
| `phpv rehash` | Regenerate shims |
| `phpv doctor [ver]` | System check and extension analysis |
| `phpv update` | Update phpv itself |
| `phpv config` | View and change settings |
| `phpv completion <shell>` | Generate shell completion |
| `phpv share <ver>` | Export a portable bundle |
| `phpv extension list\|available\|add\|remove\|pecl` | Manage extensions |
| `phpv phar install\|list\|update\|which` | Manage PHAR tools |
| `phpv pecl install\|list\|uninstall` | Use PECL directly (always takes the latest release) |
| `phpv patch update\|fetch\|status\|list` | Manage source patches |

</details>

---

## Uninstall

**Linux / macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/supanadit/phpv/main/uninstall.sh | bash
```

**Windows** (PowerShell) — ![beta](https://img.shields.io/badge/-BETA-orange)

```powershell
irm https://raw.githubusercontent.com/supanadit/phpv/main/uninstall.ps1 | iex
```

This removes `~/.phpv` (`%USERPROFILE%\.phpv` on Windows), the shell integration and, on Windows, the `PATH` entry. To skip the confirmation prompt, add `--yes` on Linux/macOS (`| bash -s -- --yes`) or `-Yes` on Windows (`& ([scriptblock]::Create((irm <url>))) -Yes`).

---

## Contributing

Bug reports, patches for old PHP versions, and Windows feedback are all welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) to get started.

If phpv saves you time, please give it a ⭐. It helps other PHP developers find it.

## License

[MIT](LICENSE) © 2025 Supan Adit Pratama

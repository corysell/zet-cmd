# Neovim Setup for zet-cmd

## Prerequisites

- **Neovim 0.10+** (for `vim.uv` support used by lazy.nvim)
- **Git** (lazy.nvim clones plugins from GitHub)
- A [Nerd Font](https://www.nerdfonts.com/) installed and set as your terminal font
  (render-markdown uses Nerd Font icons for headings, checkboxes, etc.)

## Install Neovim

### Windows (scoop)

```sh
scoop install neovim
```

### macOS (Homebrew)

```sh
brew install neovim
```

### Linux

```sh
# Ubuntu/Debian
sudo apt install neovim

# Arch
sudo pacman -S neovim
```

## Configure

Create (or replace) your Neovim config file:

| OS | Config path |
|----|-------------|
| Windows | `%LOCALAPPDATA%\nvim\init.lua` |
| macOS / Linux | `~/.config/nvim/init.lua` |

Paste the following, replacing the zet-cmd path with your local clone:

```lua
-- ── zet-cmd custom runtime ────────────────────────────────────────────────
-- Point this to wherever you cloned zet-cmd
vim.opt.runtimepath:append("/path/to/zet-cmd/contrib/nvim")

-- ── Bootstrap lazy.nvim (auto-installs on first launch) ──────────────────
local lazypath = vim.fn.stdpath("data") .. "/lazy/lazy.nvim"
if not vim.uv.fs_stat(lazypath) then
  vim.fn.system({
    "git", "clone", "--filter=blob:none",
    "https://github.com/folke/lazy.nvim.git",
    "--branch=stable",
    lazypath,
  })
end
vim.opt.runtimepath:prepend(lazypath)

-- ── Plugins ──────────────────────────────────────────────────────────────
require("lazy").setup({
  -- Treesitter: syntax parsing (required by render-markdown)
  {
    "nvim-treesitter/nvim-treesitter",
    build = ":TSUpdate",
    config = function()
      vim.treesitter.language.add("markdown")
      vim.treesitter.language.add("markdown_inline")
    end,
  },

  -- Render markdown inline: headings, bold, code blocks, tables, checkboxes
  {
    "MeanderingProgrammer/render-markdown.nvim",
    ft = { "markdown" },
    config = function()
      require("render-markdown").setup({})
    end,
  },
})
```

## First Launch

Open Neovim. On the first run:

1. **lazy.nvim** auto-installs itself
2. A UI appears showing plugins being downloaded
3. Treesitter downloads the `markdown` and `markdown_inline` parsers

This only happens once. After that, plugins load instantly.

## Usage

Open any `.md` file and render-markdown activates automatically:

- Headings get styled with icons and colors
- **Bold**, *italic*, and `code` render with proper styling
- Code blocks get background highlighting
- Tables align and get borders
- Checkboxes render as icons
- Links are styled and distinguished

### Commands

| Command | Description |
|---------|-------------|
| `:RenderMarkdown toggle` | Toggle rendering on/off |
| `:RenderMarkdown enable` | Force enable |
| `:RenderMarkdown disable` | Force disable |

### Updating Plugins

Open Neovim and run `:Lazy update` to pull the latest versions.

## What's Included from zet-cmd

The `contrib/nvim/` directory provides:

- **Custom `todo` filetype** — `todo.md` and `*.todo` files get special handling
- **Todo keybindings** — `Alt+D` toggles done, `Alt+C` toggles cancelled, `Enter` adds a new item. Both `[ ]` and `☐` markers work
- **Todo syntax highlighting** — markers, tags, and timestamps are color-coded

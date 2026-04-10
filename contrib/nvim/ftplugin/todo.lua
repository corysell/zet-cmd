-- ftplugin/todo.lua
-- Keybindings and helpers for the zet todo format.
-- Loaded automatically for todo.md / *.todo files.

local api = vim.api

local function timestamp()
  return os.date("%Y-%m-%d %H:%M")
end

-- Replace the marker glyph on the current line and return the new line.
-- Handles ☐ → ✔, ✔ → ☐ (undo done), ✘ → ☐ (undo cancelled),
-- and unmarked lines by inserting a marker after leading whitespace.
local function set_marker(line, glyph, add_tag, remove_tags)
  -- Strip any existing completion tags
  for _, tag in ipairs(remove_tags) do
    line = line:gsub("%s*" .. tag .. "%([^%)]*%)", "")
  end

  if line:match("[☐✔✘]") then
    line = line:gsub("[☐✔✘]", glyph, 1)
  else
    -- No marker yet — insert one after leading whitespace
    local indent = line:match("^(%s*)") or ""
    local rest   = line:sub(#indent + 1)
    line = indent .. glyph .. " " .. rest
  end

  if add_tag then
    line = line .. " " .. add_tag .. "(" .. timestamp() .. ")"
  end

  return line
end

local function current_line()
  return api.nvim_get_current_line()
end

local function replace_line(text)
  local row = api.nvim_win_get_cursor(0)[1] - 1
  api.nvim_buf_set_lines(0, row, row + 1, false, { text })
end

-- Toggle done: ☐ → ✔ @done(ts)  |  ✔ → ☐  |  ✘ → ✔ @done(ts)
local function toggle_done()
  local line = current_line()
  if line:match("✔") then
    replace_line(set_marker(line, "☐", nil, { "@done" }))
  else
    replace_line(set_marker(line, "✔", "@done", { "@done", "@cancelled" }))
  end
end

-- Toggle cancelled: ☐ → ✘ @cancelled(ts)  |  ✘ → ☐  |  ✔ → ✘ @cancelled(ts)
local function toggle_cancelled()
  local line = current_line()
  if line:match("✘") then
    replace_line(set_marker(line, "☐", nil, { "@cancelled" }))
  else
    replace_line(set_marker(line, "✘", "@cancelled", { "@done", "@cancelled" }))
  end
end

-- Insert a new ☐ item on the next line, inheriting indentation.
-- If the current line is a project header (ends with :) add one extra tab.
local function new_item()
  local row  = api.nvim_win_get_cursor(0)[1] - 1
  local line = current_line()
  local indent = line:match("^(%s*)") or ""
  if line:match(":%s*$") then
    indent = indent .. "\t"
  end
  local new_line = indent .. "☐ "
  api.nvim_buf_set_lines(0, row + 1, row + 1, false, { new_line })
  api.nvim_win_set_cursor(0, { row + 2, #new_line })
  vim.cmd("startinsert!")
end

-- ── Keymaps ────────────────────────────────────────────────────────────────
local opts = { buffer = true, silent = true }

-- Match Todo+ defaults where sensible
vim.keymap.set("n", "<M-d>",      toggle_done,      vim.tbl_extend("force", opts, { desc = "Toggle done" }))
vim.keymap.set("n", "<M-c>",      toggle_cancelled, vim.tbl_extend("force", opts, { desc = "Toggle cancelled" }))
vim.keymap.set("n", "<CR>",       new_item,         vim.tbl_extend("force", opts, { desc = "New todo item" }))

-- Leader alternatives for terminals where Alt bindings are awkward
vim.keymap.set("n", "<leader>td", toggle_done,      vim.tbl_extend("force", opts, { desc = "Todo: toggle done" }))
vim.keymap.set("n", "<leader>tc", toggle_cancelled, vim.tbl_extend("force", opts, { desc = "Todo: toggle cancelled" }))
vim.keymap.set("n", "<leader>tn", new_item,         vim.tbl_extend("force", opts, { desc = "Todo: new item" }))

-- ── Buffer options ─────────────────────────────────────────────────────────
vim.opt_local.wrap        = false
vim.opt_local.linebreak   = false
vim.opt_local.conceallevel = 0
vim.opt_local.expandtab   = false   -- projects and items are tab-indented
vim.opt_local.tabstop     = 2
vim.opt_local.shiftwidth  = 2

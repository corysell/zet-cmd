-- ftplugin/todo.lua
-- Keybindings and helpers for the zet todo format.
-- Loaded automatically for todo.md / *.todo files.

local api = vim.api

local function timestamp()
  return os.date("%Y-%m-%d %H:%M")
end

-- Both marker styles zet reads. A line keeps the style it already uses.
local styles = {
  glyph   = { pending = "☐", done = "✔", cancelled = "✘" },
  bracket = { pending = "[ ]", done = "[x]", cancelled = "[-]" },
}

-- Split a line into indent, state, style and the rest of the text. The marker
-- is compared as a whole string: Lua patterns work on bytes, so a class such as
-- [☐✔✘] matches single bytes of a character and would corrupt the file.
local function parse(line)
  local indent, rest = line:match("^(%s*)(.*)$")
  for style, markers in pairs(styles) do
    for state, marker in pairs(markers) do
      local head = rest:sub(1, #marker)
      if head == marker or (marker == "[x]" and head == "[X]") then
        local text = rest:sub(#marker + 1)
        if text == "" or text:match("^%s") then
          return indent, state, style, text
        end
      end
    end
  end
  return indent, nil, nil, rest
end

-- Style for lines that have no marker yet: the first one used in the buffer,
-- else the brackets from zet's own template.
local function buffer_style()
  for _, line in ipairs(api.nvim_buf_get_lines(0, 0, -1, false)) do
    local _, _, style = parse(line)
    if style then
      return style
    end
  end
  return "bracket"
end

-- Switch a line to the given state, or back to pending if it is already there.
local function toggle(line, target)
  local indent, state, style, text = parse(line)
  if not state then
    text = " " .. text
  end
  text = text:gsub("%s*@done%([^%)]*%)", ""):gsub("%s*@cancelled%([^%)]*%)", "")
  local new = state == target and "pending" or target
  line = indent .. styles[style or buffer_style()][new] .. text
  if new ~= "pending" then
    line = line .. " @" .. new .. "(" .. timestamp() .. ")"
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

local function toggle_done()
  replace_line(toggle(current_line(), "done"))
end

local function toggle_cancelled()
  replace_line(toggle(current_line(), "cancelled"))
end

-- Insert a new pending item on the next line, inheriting indentation and style.
-- If the current line is a project header (ends with :) add one extra tab.
local function new_item()
  local row  = api.nvim_win_get_cursor(0)[1] - 1
  local line = current_line()
  local indent = line:match("^(%s*)") or ""
  if line:match(":%s*$") then
    indent = indent .. "\t"
  end
  local _, _, style = parse(line)
  local new_line = indent .. styles[style or buffer_style()].pending .. " "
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

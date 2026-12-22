-- Checks the todo keybindings. Run from the repository root:
--   nvim --clean --headless -l contrib/nvim/test.lua
vim.opt.runtimepath:append(vim.fn.getcwd() .. "/contrib/nvim")
vim.g.mapleader = "\\"
vim.cmd("filetype plugin on | syntax on")

local failed = false
local function check(name, got, want)
  got = got:gsub("%(%d%d%d%d%-%d%d%-%d%d %d%d:%d%d%)", "(TS)")
  if got ~= want then
    failed = true
    io.stderr:write(("FAIL %s\n  got  %q\n  want %q\n"):format(name, got, want))
  end
end

local function press(line, keys)
  vim.cmd("enew! | file " .. vim.fn.tempname() .. "/todo.md | setfiletype todo")
  vim.api.nvim_buf_set_lines(0, 0, -1, false, { line })
  vim.api.nvim_feedkeys(vim.api.nvim_replace_termcodes(keys, true, false, true), "x", false)
  return table.concat(vim.api.nvim_buf_get_lines(0, 0, -1, false), "\n")
end

local done, cancel = "<M-d>", "<M-c>"
check("glyph done", press("\t☐ a — b", done), "\t✔ a — b @done(TS)")
check("glyph undo", press("\t✔ a @done(2026-01-01 10:00)", done), "\t☐ a")
check("glyph cancel", press("\t✔ a @done(2026-01-01 10:00)", cancel), "\t✘ a @cancelled(TS)")
check("bracket done", press("\t[ ] a", done), "\t[x] a @done(TS)")
check("bracket undo", press("\t[X] a @done(2026-01-01 10:00)", done), "\t[ ] a")
check("bracket cancel", press("\t[ ] a", cancel), "\t[-] a @cancelled(TS)")
check("no marker", press("\tplain “quoted”", done), "\t[x] plain “quoted” @done(TS)")
check("new after bracket", press("\t[x] a", "<CR>"), "\t[x] a\n\t[ ] ")
check("new after glyph", press("\t☐ a", "<CR>"), "\t☐ a\n\t☐ ")
check("new after header", press("Todo:", "<CR>"), "Todo:\n\t[ ] ")

press("\t[x] a", "")
local group = vim.fn.synIDattr(vim.fn.synID(1, 3, 1), "name")
check("bracket highlight", group, "TodoDone")

if failed then
  os.exit(1)
end
print("ok")

if exists("b:current_syntax")
  finish
endif

" Inline tags cluster — matched inside line-level items
syntax cluster TodoInline contains=TodoTag,TodoTimestamp,TodoCritical,TodoHigh,TodoLow,TodoToday,TodoEstimate

" ── Line-level items ────────────────────────────────────────────────────────
syntax match TodoDone      /^\s*\%(✔\|\[[xX]\]\).*$/  contains=@TodoInline
syntax match TodoCancelled /^\s*\%(✘\|\[-\]\).*$/  contains=@TodoInline
syntax match TodoPending   /^\s*\%(☐\|\[ \]\).*$/  contains=@TodoInline

" Project header: any non-item line ending with a colon, optionally followed
" by stats like "(3) 1h 30m"
syntax match TodoProject /^[^ \t☐✔✘].\{-}:\s*\%((\d[^)]*)\)\?\s*\%(\d[dhm0-9 ]*\)\?\s*$/ contains=@TodoInline

" Archive section header
syntax match TodoArchive /^Archive:\s*$/

" Indented notes / plain-text descriptions
syntax match TodoNote /^\s\+\%(\[[ xX-]\]\)\@![^ \t☐✔✘].*/  contains=@TodoInline

" ── Inline items (order matters: specific before generic) ───────────────────
" Timestamps like @done(2026-04-08 10:42) — matched before generic @tag
syntax match TodoTimestamp /@\%(done\|started\|lasted\|est\|cancelled\)([^)]*)/ contained

" Special priority tags — override generic @tag coloring
syntax match TodoCritical /@critical/ contained
syntax match TodoHigh     /@high/     contained
syntax match TodoLow      /@low/      contained
syntax match TodoToday    /@today/    contained

" Time estimates like @1h30m
syntax match TodoEstimate /@\d\+[dhm][0-9dhm]*/  contained

" Generic @tag — catch-all, defined last so specifics above take priority
syntax match TodoTag /@\w\+/  contained

" ── Highlight groups ────────────────────────────────────────────────────────
" Link to standard groups first for terminals without guicolors
highlight default link TodoProject   Statement
highlight default link TodoPending   Normal
highlight default link TodoDone      Comment
highlight default link TodoCancelled NonText
highlight default link TodoArchive   Keyword
highlight default link TodoNote      NonText
highlight default link TodoTag       Function
highlight default link TodoTimestamp SpecialComment
highlight default link TodoEstimate  Number
highlight default link TodoCritical  Error
highlight default link TodoHigh      WarningMsg
highlight default link TodoLow       Directory
highlight default link TodoToday     Constant

" Richer GUI colours when termguicolors is on
if has("termguicolors") && &termguicolors
  highlight TodoProject   guifg=#4EC9B0 gui=bold      cterm=bold
  highlight TodoPending   guifg=#D4D4D4
  highlight TodoDone      guifg=#6A9955
  highlight TodoCancelled guifg=#606060 gui=strikethrough
  highlight TodoArchive   guifg=#C586C0 gui=bold      cterm=bold
  highlight TodoNote      guifg=#858585
  highlight TodoTag       guifg=#DCDCAA
  highlight TodoTimestamp guifg=#608B4E
  highlight TodoEstimate  guifg=#569CD6
  highlight TodoCritical  guifg=#F44747 gui=bold      cterm=bold
  highlight TodoHigh      guifg=#CE9178
  highlight TodoLow       guifg=#569CD6
  highlight TodoToday     guifg=#C586C0
endif

let b:current_syntax = "todo"

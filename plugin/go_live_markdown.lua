if vim.g.loaded_go_live_markdown then
    return
end
vim.g.loaded_go_live_markdown = 1

local function host_prog()
    if vim.g.go_live_markdown_host_prog ~= nil then
        return vim.fn.expand(vim.g.go_live_markdown_host_prog, true)
    end

    local source = debug.getinfo(1, "S").source
    local script_path = source:sub(1, 1) == "@" and source:sub(2) or source
    local repo_root = vim.fn.fnamemodify(script_path, ":h:h")
    local local_bin = repo_root .. "/bin/go-live-markdown-nvim"
    if vim.fn.executable(local_bin) == 1 then
        return local_bin
    end

    return vim.fn.exepath("go-live-markdown-nvim")
end

local group = vim.api.nvim_create_augroup("go_live_markdown_updates", { clear = true })

local function require_host(host)
    local prog = host_prog()
    if prog == "" then
        vim.notify(
            "go-live-markdown host binary not found; run ./build or set g:go_live_markdown_host_prog",
            vim.log.levels.ERROR
        )
        return 0
    end

    local channel = vim.fn["provider#Poll"]({ prog }, host.orig_name, "$NVIM_GO_LIVE_MARKDOWN_LOG_FILE", {
        on_exit = function()
            vim.api.nvim_clear_autocmds({ group = group })
        end,
    })

    vim.api.nvim_create_autocmd({ "TextChanged", "TextChangedI", "BufEnter" }, {
        group = group,
        pattern = "*.md",
        callback = function()
            vim.api.nvim_call_function("GoLiveMarkdownInternalUpdate", {})
        end,
    })

    vim.api.nvim_create_autocmd({ "CursorMoved", "CursorMovedI" }, {
        group = group,
        pattern = "*.md",
        callback = function()
            vim.api.nvim_call_function("GoLiveMarkdownInternalCursor", {})
        end,
    })

    return channel
end

vim.fn["remote#host#Register"]("go_live_markdown", "*", require_host)

vim.cmd([[call remote#host#RegisterPlugin('go_live_markdown', '0', [
\ {'type': 'command', 'name': 'GoLiveMarkdownStart', 'sync': 1, 'opts': {}},
\ {'type': 'function', 'name': 'GoLiveMarkdownInternalUpdate', 'sync': 1, 'opts': {}},
\ {'type': 'function', 'name': 'GoLiveMarkdownInternalCursor', 'sync': 1, 'opts': {}},
\ ])]])

local WidgetContainer = require("ui/widget/container/widgetcontainer")
local UIManager = require("ui/uimanager")
local InfoMessage = require("ui/widget/infomessage")
local InputDialog = require("ui/widget/inputdialog")
local ButtonDialog = require("ui/widget/buttondialog")
local ConfirmBox = require("ui/widget/confirmbox")
local Dispatcher = require("dispatcher")
local lfs = require("libs/libkoreader-lfs")
local _ = require("gettext")
local source = debug.getinfo(1, "S").source
local Backend = dofile(source:match("^@(.*/)") .. "backend.lua")

local BookBasket = WidgetContainer:extend{name="bookbasket", is_doc_only=false}
local UI_VERSION = "0.9.0-beta.1"
local PAGE_SIZE = 6

local function row(text, callback)
    if text=="Back" or text=="Back to basket" then
        -- Run after ButtonDialog finishes dispatching the tap. Bind the close
        -- action explicitly for KOReader versions that use the close ID.
        return {{text=text, id="close", callback=function() UIManager:nextTick(callback) end}}
    end
    return {{text=text, callback=callback}}
end

local function isEPUB(path)
    return type(path) == "string" and path:lower():sub(-5) == ".epub"
        and lfs.attributes(path, "mode") == "file"
end

function BookBasket:onDispatcherRegisterActions()
    Dispatcher:registerAction("bookbasket_open", {
        category="none", event="BookBasketOpen",
        title=_("Open BookBasket"), general=true,
    })
end

function BookBasket:init()
    self.panels = {}
    self:onDispatcherRegisterActions()
    self.ui.menu:registerToMainMenu(self)
end

function BookBasket:onBookBasketOpen()
    UIManager:nextTick(function() self:showHome() end)
end

-- Keep the main window below every sub-screen. Only an explicit exit or
-- opening an EPUB should dismiss the BookBasket session.
function BookBasket:present(widget)
    local shown = {}
    for _,w in ipairs(self.panels or {}) do
        if UIManager:isWidgetShown(w) then shown[#shown+1] = w end
    end
    shown[#shown+1] = widget
    self.panels = shown
    UIManager:show(widget)
    return widget
end

function BookBasket:dismiss(widget)
    if not widget then return end
    -- Closing an explicit panel must not depend on visibility bookkeeping.
    -- UIManager owns the actual widget stack; remove our reference as well.
    UIManager:close(widget)
    for i=#(self.panels or {}),1,-1 do
        if self.panels[i]==widget then table.remove(self.panels,i) end
    end
end

function BookBasket:closeAll()
    for i = #(self.panels or {}), 1, -1 do
        self:dismiss(self.panels[i])
    end
    self.panels = {}
    self.homeDialog = nil
    self.networkPending = nil -- invalidate delayed network callbacks
end

function BookBasket:message(text)
    self:present(InfoMessage:new{text=tostring(text or "Unknown error")})
end

function BookBasket:dialog(title, buttons, locked)
    return self:present(ButtonDialog:new{
        title=title, buttons=buttons, width_factor=0.94,
        dismissable=not locked,
    })
end

function BookBasket:input(title, value, action)
    local dialog
    dialog = InputDialog:new{
        title=title, input=tostring(value or ""),
        buttons={{
            {text=_("Cancel"), id="close", callback=function() self:dismiss(dialog) end},
            {text=_("OK"), is_enter_default=true, callback=function()
                local success, err = action(dialog:getInputText())
                if not success then self:message(err or "Invalid input"); return end
                self:dismiss(dialog)
                if type(success) == "function" then
                    UIManager:nextTick(success)
                end
            end},
        }},
    }
    self:present(dialog)
    dialog:onShowKeyboard()
end

function BookBasket:brandedHome(rows)
    -- Public ButtonDialog API; the rest of the plugin keeps its existing dialogs.
    local buttons = {
        rows[1],
        rows[2],
        {rows[3][1], rows[4][1]},
        {rows[5][1], rows[6][1]},
        {rows[7][1], rows[8][1]},
        rows[9],
        rows[10],
        rows[11],
    }
    local ok, dialog = pcall(function()
        local Screen = require("device").screen
        local Font = require("ui/font")
        local Geom = require("ui/geometry")
        local IconWidget = require("ui/widget/iconwidget")
        local TextWidget = require("ui/widget/textwidget")
        local HorizontalGroup = require("ui/widget/horizontalgroup")
        local HorizontalSpan = require("ui/widget/horizontalspan")
        local CenterContainer = require("ui/widget/container/centercontainer")
        local dlg = ButtonDialog:new{
            buttons=buttons, width_factor=0.94, dismissable=false,
        }
        local size = Screen:scaleBySize(34)
        local brand = HorizontalGroup:new{
            align="center",
            IconWidget:new{
                file=source:match("^@(.*/)").."bookbasket.svg",
                width=size, height=size, alpha=true,
            },
            HorizontalSpan:new{width=Screen:scaleBySize(10)},
            TextWidget:new{
                text="BookBasket",
                face=Font:getFace("smallinfofont", 27),
                bold=true,
            },
        }
        assert(type(dlg.title_group_width)=="number", "No title area")
        local header_size = brand:getSize()
        assert(header_size.w<=dlg.title_group_width, "Header too wide")
        dlg:addWidget(CenterContainer:new{
            dimen=Geom:new{
                w=dlg.title_group_width,
                h=header_size.h+Screen:scaleBySize(18),
            },
            brand,
        }, true)
        return dlg
    end)
    if not ok then
        pcall(function() require("logger").warn("BookBasket branded header:", tostring(dialog)) end)
        -- If a KOReader build changes its widget API, BookBasket stays usable.
        dialog = ButtonDialog:new{
            title="BookBasket", title_align="center",
            buttons=buttons, width_factor=0.94, dismissable=false,
        }
    end
    return self:present(dialog)
end

function BookBasket:showHome()
    if self.homeDialog and UIManager:isWidgetShown(self.homeDialog) then return end
    local dialog
    dialog=self:brandedHome({
        row("Discover books",function() self:showDiscover() end),
        row("Search books (IRC)",function() self:search() end),
        row("Last search results",function() self:showLastSearch() end),
        row("Manage providers",function() self:showProviders(1) end),
        row("My basket",function() self:showBasket() end),
        row("Downloaded books",function() self:showDownloads(1) end),
        row("Clean filenames",function() self:showRename(1) end),
        row("Download history",function() self:showHistory(1) end),
        row("Settings",function() self:showSettings() end),
        row("Connection & diagnostics",function() self:showTools() end),
        row("Exit BookBasket",function()
            if self.activeJob or self.queueState then self:message("Cancel the current operation first."); return end
            self:closeAll()
        end),
    })
    self.homeDialog=dialog
end

function BookBasket:onSuspend()
    if self.queueState and self.queueState.suspend then self.queueState.suspend() end
    self.networkPending=nil
end

function BookBasket:onCloseWidget()
    self.queueState=nil
    self.networkPending=nil
    if self.activeJob then self.activeJob:cancel() end
    self:closeAll()
end

function BookBasket:showVersion()
    local d,e=Backend.run("version")
    if not d then self:message(e); return end
    self:message("BookBasket\n\nUI: "..UI_VERSION.."\nBackend: "..d.version..
        "\nBase: "..d.base_version.."\n"..d.platform.."/"..d.architecture)
end

function BookBasket:showHealth()
    local d,e=Backend.run("health")
    if not d then self:message(e); return end
    self:message("Backend ready: "..tostring(d.backend_ready)..
        "\nStorage writable: "..tostring(d.storage_writable)..
        "\nGo heap: "..string.format("%.1f KiB",d.heap_alloc_bytes/1024))
end

function BookBasket:showTools()
    local dialog
    dialog=self:dialog("Connection & diagnostics",{
        row("Connection setup",function() self:showConnectionSetup() end),
        row("IRC connection test",function() self:checkIRC() end),
        row("Backend diagnostics",function() self:showHealth() end),
        row("About BookBasket",function() self:showVersion() end),
        row("Back",function() self:dismiss(dialog) end),
    })
end

local function trustLabel(mode)
    if mode=="pinned" then return "Approved key" end
    return "Strict"
end

function BookBasket:trustOptions(settings, on_updated)
    local dialog
    local function save(mode,pin)
        local update={irc_tls_mode=mode}
        if pin then update.irc_tls_pin=pin end
        local result,e=Backend.run("settings-update",update)
        if not result then self:message(e); return end
        self:dismiss(dialog)
        on_updated()
    end
    dialog=self:dialog("IRC TLS trust\nCurrent: "..trustLabel(settings.irc_tls_mode),{
        row("Strict certificate verification",function() save("strict") end),
        row("Approve a public key fingerprint",function()
            self:input("SHA-256 public key fingerprint",settings.irc_tls_pin or "",function(pin)
                pin=pin:gsub("%s",""):lower()
                if #pin~=64 or not pin:match("^[0-9a-f]+$") then return nil,"Expected 64 hexadecimal characters" end
                return function()
                    self:present(ConfirmBox:new{
                        text="Approve this IRC public key?\n\n"..pin..
                            "\n\nApprove only after checking the full fingerprint with a trusted independent source. An unverified connection cannot authenticate its own key.",
                        ok_text="Approve key",
                        ok_callback=function() UIManager:nextTick(function() save("pinned",pin) end) end,
                    })
                end
            end)
        end),
        row("Back",function() self:dismiss(dialog) end),
    })
end

-- Certificate inspection is TLS-only. It does not register with IRC.
function BookBasket:inspectFirstKey(settings, setup)
    self:runJob("irc-key-probe",nil,settings.search_timeout_seconds,"Inspecting server certificate",function(d,cancelled)
        if cancelled then self:message("Operation cancelled. No key approved."); return end
        local pin=d.fingerprint
        if d.identity_verified~=false or type(d.observation_id)~="string" or
            type(pin)~="string" or #pin~=64 or not pin:match("^[0-9a-f]+$") then
            self:message("Unexpected server key response. Nothing was approved.");return
        end
        local dialog
        local route=tostring(d.ipv4 or "Unknown")
        local via=(d.route_source=="historical IPv4 hint") and " (historical route hint)" or ""
        dialog=self:dialog("First-time IRC connection\n\nServer identity NOT verified.\nAddress: "..route..via.."\nSHA-256 public key:\n"..
            pin:sub(1,32).."\n"..pin:sub(33).."\n\nAn attacker could intercept the first connection. "..
            "Check this key independently if possible. Future connections will require this exact key.",{
            row("Trust and remember key",function()
                self:present(ConfirmBox:new{
                    text="Trust this observed key?\n\nOnly continue if you have verified it independently or accept the risk of an unverified first connection. No automatic replacement is allowed.",
                    ok_text="Trust key",
                    ok_callback=function()
                        UIManager:nextTick(function()
                            self:runJob("irc-key-approve",{
                                observation_id=d.observation_id,fingerprint=pin,confirm=true,
                            },settings.search_timeout_seconds,"Confirming selected key",function(saved)
                                self:dismiss(dialog)
                                self:dismiss(setup)
                                self:showConnectionSetup()
                                self:message("Key remembered. Identity is not independently verified. Select Test connection.")
                            end,function(err)
                                self:connectionFailure(err or "Key was not approved")
                            end)
                        end)
                    end,
                })
            end),
            row("Cancel",function() self:dismiss(dialog) end),
        },true)
    end,function(err) self:connectionFailure(err or "Certificate inspection failed") end)
end

function BookBasket:showConnectionSetup()
    local settings,e=Backend.run("settings")
    if not settings then self:message(e); return end
    local dialog
    local function refresh()
        self:dismiss(dialog)
        self:showConnectionSetup()
    end
    local buttons={row("Test connection",function() self:checkIRC() end)}
    local text="Connection setup\n\nTLS: "..trustLabel(settings.irc_tls_mode)
    if settings.irc_tls_mode=="strict" and (not settings.irc_tls_pin or settings.irc_tls_pin=="") then
        text=text.."\nStrict verification is the default. For a legacy certificate, inspect the server key or enter an independently verified fingerprint."
        buttons[#buttons+1]=row("Inspect legacy server key",function() self:inspectFirstKey(settings,dialog) end)
    else
        text=text.."\nThe saved key is not replaced automatically. Verify any changed key independently."
    end
    buttons[#buttons+1]=row("Configure certificate trust",function() self:trustOptions(settings,refresh) end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog(text,buttons,true)
end

-- Use KOReader's native directory browser. A typed path remains available
-- on older builds where the chooser API is unavailable.
function BookBasket:browseFolder(current, action)
    local info,e=Backend.run("storage-info")
    if not info then self:message(e); return end
    local path=current
    if type(path)~="string" or lfs.attributes(path,"mode")~="directory" then
        path=info.root
    end
    local ok,chooser=pcall(function()
        local PathChooser=require("ui/widget/pathchooser")
        return PathChooser:new{
            select_directory=true, select_file=false, show_files=false,
            path=path,
            onConfirm=function(selected)
                if type(selected)~="string" or selected=="" then return end
                UIManager:nextTick(function()
                    local done,err=action(selected)
                    if not done then self:message(err or "Folder not accepted")
                    elseif type(done)=="function" then done() end
                end)
            end,
        }
    end)
    if ok and chooser then
        self:present(chooser)
    else
        self:input("Book folder (absolute path)",path,action)
    end
end

function BookBasket:chooseDownloadDirectory(settings, on_updated)
    local info,e=Backend.run("storage-info")
    if not info then self:message(e);return end
    local dialog
    local function save(path)
        local d,err=Backend.run("settings-update",{download_directory=path})
        if not d then return nil,err end
        return function()
            self:dismiss(dialog)
            on_updated()
            self:message("Download folder saved. Existing books have not been moved.")
        end
    end
    local function use(path)
        local done,err=save(path)
        if not done then self:message(err);return end
        done()
    end
    local buttons={
        row("Browse folders",function() self:browseFolder(settings.download_directory,save) end),
        row("Use default BookBasket folder",function() use(info.default_download_directory) end),
        row("Enter folder path",function() self:input("Download folder (absolute path)",settings.download_directory,save) end),
        row("Back",function() self:dismiss(dialog) end),
    }
    dialog=self:dialog("Download folder\n\n"..settings.download_directory..
        "\n\nChanging this folder affects future downloads; existing books stay where they are.",buttons,true)
end

function BookBasket:showSettings()
    local s,e=Backend.run("settings")
    if not s then self:message(e); return end
    local dialog
    local function refresh()
        self:dismiss(dialog)
        self:showSettings()
    end
    local function edit(label,key,number)
        -- Keep settings underneath the input, so Cancel always goes back to it.
        self:input(label,s[key],function(value)
            if number then
                value=tonumber(value)
                if not value or value~=math.floor(value) then return nil,"Enter a whole number" end
            end
            local updated,err=Backend.run("settings-update",{[key]=value})
            if not updated then return nil,err end
            return refresh
        end)
    end
    dialog=self:dialog("BookBasket settings",{
        row("Nickname: "..s.nickname,function() edit("Nickname","nickname") end),
        row("Search bot: "..s.irc_search_bot,function() edit("Search bot","irc_search_bot") end),
        row("IRC TLS: "..trustLabel(s.irc_tls_mode),function() self:trustOptions(s,refresh) end),
        row("Download directory",function() self:chooseDownloadDirectory(s,refresh) end),
        row("EPUB only: "..(s.epub_only and "On" or "Off"),function()
            local updated,err=Backend.run("settings-update",{epub_only=not s.epub_only})
            if not updated then self:message(err); return end
            refresh()
        end),
        row("Search timeout: "..s.search_timeout_seconds.."s",function() edit("Search timeout","search_timeout_seconds",true) end),
        row("Download timeout: "..s.download_timeout_seconds.."s",function() edit("Download timeout","download_timeout_seconds",true) end),
        row("Remove newly saved books from basket: "..(s.queue_auto_remove and "On" or "Off"),function()
            local updated,err=Backend.run("settings-update",{queue_auto_remove=not s.queue_auto_remove})
            if not updated then self:message(err);return end
            refresh()
        end),
        row("Back",function() self:dismiss(dialog) end),
    })
end

local networkCommands={
    search=true, download=true, ["irc-check"]=true, ["irc-key-probe"]=true,
    ["irc-key-approve"]=true, ["providers-refresh"]=true, ["discover-list"]=true, ["discover-cover"]=true, ["discover-reviews"]=true,
}

local function connectionSummary(err)
    local raw=tostring(err or "Unknown error")
    local lower=raw:lower()
    if lower:find("network is unreachable",1,true) or lower:find("no route to host",1,true) then
        return "No network route. Connect to Wi-Fi, then retry."
    elseif lower:find("certificate",1,true) or lower:find("x509",1,true) or lower:find("public key",1,true) then
        return "Server certificate or approved key could not be verified. Check Connection setup. Do not approve an unfamiliar key without checking it."
    elseif lower:find("timed out",1,true) or lower:find("timeout",1,true) or lower:find("irc endpoints",1,true) then
        return "The server could not be reached. Check Wi-Fi and try again."
    end
    if #raw>280 then return raw:sub(1,280).."..." end
    return raw
end

function BookBasket:withNetwork(action,on_failure)
    local function fail(msg) if on_failure then on_failure(msg) else self:message(msg) end end
    local ok,mgr=pcall(require,"ui/network/manager")
    if not ok then
        fail("KOReader network manager unavailable. Enable Wi-Fi manually and update KOReader if needed.")
        return
    end
    local token={}
    self.networkPending=token
    local function ready()
        if self.networkPending~=token then return end
        if not self.homeDialog then self.networkPending=nil;return end
        if type(mgr.isConnected)=="function" then
            local checked,connected=pcall(mgr.isConnected,mgr)
            if checked and not connected then self.networkPending=nil;fail("Wi-Fi is not connected. Retry when online.");return end
        end
        local home=self.homeDialog
        UIManager:nextTick(function()
            if self.networkPending~=token then return end
            self.networkPending=nil
            if self.homeDialog==home and not self.activeJob then action() end
        end)
    end
    -- NetworkMgr presents its own prompt, if required, and invokes the
    -- callback after connecting. A cancelled prompt never starts a child job.
    local method=mgr.runWhenConnected or mgr.runWhenOnline
    if type(method)~="function" then
        self.networkPending=nil
        fail("KOReader cannot request Wi-Fi on this version. Update KOReader.")
        return
    end
    UIManager:scheduleIn(75,function()
        if self.networkPending==token then self.networkPending=nil; if on_failure then fail("Wi-Fi request cancelled or timed out.") end end
    end)
    local called,err=pcall(method,mgr,ready)
    if not called and self.networkPending==token then
        self.networkPending=nil
        fail("Could not request Wi-Fi. Enable it manually and retry.")
        pcall(function() require("logger").warn("BookBasket Wi-Fi:",tostring(err)) end)
    end
end

function BookBasket:runJob(command,payload,timeout,title,on_success,on_failure)
    if self.activeJob or self.queueState or self.queueBlocked then self:message("Another BookBasket operation is running.");return end
    local function launch()
        self:launchJob(command,payload,timeout,title,on_success,on_failure)
    end
    if networkCommands[command] then
        self:withNetwork(launch)
    else
        launch()
    end
end

function BookBasket:launchJob(command,payload,timeout,title,on_success,on_failure)
    if self.activeJob then self:message("Another BookBasket operation is running."); return end
    local waiting,job,lastText,cancelRequested
    local e
    local function render(force)
        if not job or self.activeJob ~= job then return end
        local p=job:progress()
        local text=title.."\n\n"..(cancelRequested and "Cancelling — please wait" or (p.phase or "Working"))
        if not cancelRequested and p.total and p.total>0 then
            -- Quantise progress for e-ink: repaint on phase changes or 10% steps.
            local percent=math.min(100,math.max(0,math.floor(10*(p.bytes or 0)/p.total)*10))
            text=text.."\n"..percent.."%"
        end
        if not force and text==lastText and waiting and UIManager:isWidgetShown(waiting) then return end
        lastText=text
        self:dismiss(waiting)
        local buttons={row("Refresh progress",function() render(true) end)}
        if not cancelRequested then
            buttons[#buttons+1]=row("Cancel",function()
                local ok,err=job:cancel()
                if not ok then self:message(err); return end
                cancelRequested=true
                render(true)
            end)
        end
        waiting=self:dialog(text,buttons,true)
    end
    job,e=Backend.start(command,payload,timeout,function(data,err)
        self.activeJob=nil
        self:dismiss(waiting)
        if not data then
            if on_failure then on_failure(err or "Operation failed"); return end
            if cancelRequested and err=="operation cancelled" then self:message("Operation cancelled.")
            elseif networkCommands[command] then self:connectionFailure(err)
            else self:message(err) end
            return
        end
        on_success(data,cancelRequested)
    end)
    if not job then if on_failure then on_failure(e or "Cannot start job") else self:message(e) end; return end
    self.activeJob=job
    render(true)
    local function tick()
        if self.activeJob~=job then return end
        render(false)
        UIManager:scheduleIn(1,tick)
    end
    UIManager:scheduleIn(1,tick)
end

function BookBasket:checkIRC()
    local s,e=Backend.run("settings")
    if not s then self:message(e); return end
    self:runJob("irc-check",nil,s.search_timeout_seconds,"Connecting to IRC",function(d)
        self:message("IRC registration successful\n\nServer: "..d.server..
            "\nTLS: "..trustLabel(d.tls_mode))
    end,function(err)
        if err=="operation cancelled" then self:message("Operation cancelled."); return end
        self:connectionFailure(err)
    end)
end

function BookBasket:connectionFailure(err)
    local dialog
    local raw=tostring(err or "Unknown error")
    dialog=self:dialog("Connection failed\n\n"..connectionSummary(raw),{
        row("Connection setup",function() self:dismiss(dialog); self:showConnectionSetup() end),
        row("Technical details",function()
            local details
            details=self:dialog(raw:sub(1,1000)..(#raw>1000 and "\n[Details truncated]" or ""),{
                row("Back",function() self:dismiss(details) end),
            })
        end),
        row("Back",function() self:dismiss(dialog) end),
    },true)
end

function BookBasket:search(prefill)
    if self.activeJob then self:message("A BookBasket operation is already running."); return end
    self:input("Search IRCHighway",prefill or self.lastQuery or "",function(query)
        if not query:match("%S") then return nil,"Enter a title or author" end
        return function()
            local s,e=Backend.run("settings")
            if not s then self:message(e); return end
            self:runJob("search",{query=query},s.search_timeout_seconds,"Searching IRC",function(d)
                self.lastQuery=query
                self.lastResults=d
                self.lastPage=1
                self:showLastSearch(d)
            end,function(err)
                if err=="operation cancelled" then self:message("Operation cancelled."); return end
                local lower=tostring(err or ""):lower()
                if lower:find("tls",1,true) or lower:find("certificate",1,true) or lower:find("irc endpoints",1,true) then
                    self:connectionFailure(err)
                else
                    self:connectionFailure(err or "Search failed")
                end
            end)
        end
    end)
end

function BookBasket:showLastSearch(fresh)
    local d,e=fresh,nil
    if not d then d,e=Backend.run("last-search") end
    if not d then self:message(e); return end
    self.lastResults=d
    self.lastQuery=d.query or self.lastQuery
    local note=(d.query and (d.query.." — ") or "")..#d.books.." shown / "..d.total.." enabled / "..(d.all_total or d.total).." total"
    if d.cache_warning then note=note.."\n"..d.cache_warning end
    self:showBooks(d.books,self.lastPage or 1,false,note)
end

local function bookText(b)
    local title=b.title or "Untitled"
    local author=b.author and b.author~="" and b.author or "Unknown author"
    local text=title.."\n\n"..author
    if b.source=="irc" then
        text=text.."\n\n"..(b.format or ""):upper().." | "..(b.size or "N/A")..
            "\nProvider: "..(b.server or "")
    end
    return text
end

function BookBasket:openBook(path)
    if not isEPUB(path) then self:message("The EPUB is no longer available."); return end
    if self.activeJob then self:message("Wait for the operation to finish."); return end
    self:closeAll()
    UIManager:nextTick(function()
        local ok,err=pcall(function()
            local ReaderUI=require("apps/reader/readerui")
            ReaderUI:showReader(path)
        end)
        if not ok then self:showHome(); self:message("Unable to open EPUB: "..tostring(err)) end
    end)
end

-- BookBasket Discover: read-only Hardcover discovery. Search is always a
-- user-confirmed, editable prefill; no download is started by discovery.
local discoverCharts={
    {id="week",label="Trending this week"},
    {id="month",label="Trending this month"},
    {id="three_month",label="Trending over 3 months"},
    {id="one_year",label="Trending this year"},
    {id="all",label="All-time popular"},
}
local function discoverShort(s,limit)
    s=tostring(s or ""):gsub("[\r\n\t]+"," ")
    local out,n={},0
    for char in s:gmatch("[%z\1-\127\194-\244][\128-\191]*") do
        n=n+1
        if n>limit then return table.concat(out).."…" end
        out[#out+1]=char
    end
    return table.concat(out)
end
local function discoverRating(rating,count)
    local n=tonumber(rating)
    if not n or n<0 or n>5 or not count or count==0 then return "Not rated" end
    return string.format("%.2f / 5",n).." ("..tostring(count).." ratings)"
end
function BookBasket:discoverError(err)
    if err=="operation cancelled" then self:message("Operation cancelled.");return end
    local text=tostring(err or "Unknown error")
    if text:find("HTTP 401",1,true) or text:find("HTTP 403",1,true) then
        self:message("Hardcover access refused. Check key expiry and read-only permissions.\n\nOpen Discover and replace the API key.")
    elseif text:find("HTTP 429",1,true) then
        self:message("Hardcover rate limit reached. Try again later.")
    else
        self:message("Discover: "..connectionSummary(err))
    end
end
function BookBasket:discoverKey(on_done)
    local dlg
    dlg=InputDialog:new{
        title="Hardcover read-only API key",
        description="Create a scoped key at hardcover.app/account/api. The test key is kept in private temporary storage, not USB settings. Disconnect to erase it.",
        text_type="password",input="",
        buttons={{
            {text="Cancel",id="close",callback=function() self:dismiss(dlg) end},
            {text="Connect",is_enter_default=true,callback=function()
                local key=dlg:getInputText()
                local result,e=Backend.runSecret("discover-token-set",key)
                key=nil
                if not result then self:message(e or "Could not store key.");return end
                self:dismiss(dlg)
                self.discoverPages={}
                UIManager:nextTick(on_done)
            end},
        }},
    }
    self:present(dlg);dlg:onShowKeyboard()
end
function BookBasket:showDiscover()
    local d,e=Backend.run("discover-status")
    if not d then self:message(e);return end
    local dialog,buttons=nil,{}
    local function reopen()
        self:dismiss(dialog);self:showDiscover()
    end
    if d.connected then
        for _,entry in ipairs(discoverCharts) do
            local chart=entry
            buttons[#buttons+1]=row(chart.label,function() self:showDiscoverPage(chart,0,false) end)
        end
        buttons[#buttons+1]=row("Replace API key",function() self:discoverKey(reopen) end)
        buttons[#buttons+1]=row("Disconnect Hardcover",function()
            self:present(ConfirmBox:new{
                text="Remove the temporary Hardcover key and cached covers? Your Hardcover account and BookBasket library will not be changed.",
                ok_text="Disconnect",
                ok_callback=function()
                    UIManager:nextTick(function()
                        local result,err=Backend.run("discover-disconnect")
                        if not result then self:message(err);return end
                        self.discoverPages={};reopen()
                    end)
                end,
            })
        end)
    else
        buttons[#buttons+1]=row("Connect Hardcover",function() self:discoverKey(reopen) end)
    end
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog("BookBasket Discover\n"..(d.connected and "Source: Hardcover" or "Connect a read-only Hardcover API key to browse charts."),buttons)
end
function BookBasket:showDiscoverPage(chart,offset,refresh)
    local key=chart.id..":"..tostring(offset)
    self.discoverPages=self.discoverPages or {}
    local function render(data)
        local dialog,buttons=nil,{}
        local list=data.books or {}
        for _,entry in ipairs(list) do
            local book=entry
            local label="#"..tostring(book.rank).." "..discoverShort(book.title,55)
            buttons[#buttons+1]=row(label,function() self:showDiscoverBook(book) end)
        end
        local nav={}
        if offset>0 then nav[#nav+1]={text="Previous",callback=function() self:dismiss(dialog);self:showDiscoverPage(chart,offset-5,false) end} end
        if data.has_next then nav[#nav+1]={text="Next",callback=function() self:dismiss(dialog);self:showDiscoverPage(chart,offset+5,false) end} end
        if #nav>0 then buttons[#buttons+1]=nav end
        buttons[#buttons+1]=row("Refresh chart",function() self:dismiss(dialog);self:showDiscoverPage(chart,offset,true) end)
        buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
        local note=#list==0 and "\nNo books returned." or ("\nRanks "..tostring(offset+1).."–"..tostring(offset+(data.requested or #list)))
        dialog=self:dialog(chart.label..note.."\nSource: Hardcover",buttons)
    end
    if not refresh and self.discoverPages[key] then render(self.discoverPages[key]);return end
    self:runJob("discover-list",{duration=chart.id,offset=offset},65,"Discover books",function(data,cancelled)
        if cancelled then return end
        self.discoverPages[key]=data
        render(data)
    end,function(err) self:discoverError(err) end)
end
function BookBasket:discoverText(title,text)
    local ok,viewer=pcall(function()return require("ui/widget/textviewer"):new{title=title,text=text} end)
    if ok then self:present(viewer) else self:message(text) end
end
function BookBasket:showDiscoverCover(book)
    local function render(d)
        if not d.path or lfs.attributes(d.path,"mode")~="file" then
            self:message("Cover unavailable. You can retry from this book's page.");return
        end
        local ok,viewer=pcall(function()
            return require("ui/widget/imageviewer"):new{file=d.path,title=book.title,with_title_bar=true}
        end)
        if ok then self:present(viewer) else self:message("Cover display unavailable on this KOReader version.") end
    end
    local d=Backend.run("discover-cover-cached",{id=book.id})
    if d and d.path then render(d);return end
    self:runJob("discover-cover",{id=book.id},65,"Loading book cover",function(result,cancelled)
        if not cancelled then render(result) end
    end,function(err) self:discoverError(err) end)
end
function BookBasket:showDiscoverReviews(book)
    self:runJob("discover-reviews",{id=book.id},65,"Community reviews",function(d,cancelled)
        if cancelled then return end
        local reviews=d.reviews or {}
        local dialog,buttons=nil,{}
        for i,entry in ipairs(reviews) do
            local review=entry
            local name=review.username and review.username~="" and review.username or ("Review "..tostring(i))
            local label=discoverShort(name,30)
            if tonumber(review.rating) then label=label.." · "..string.format("%.1f / 5",review.rating) end
            buttons[#buttons+1]=row(label,function()
                self:discoverText(name.." — Hardcover",review.text or "")
            end)
        end
        buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
        local note=#reviews>0 and ("\n"..#reviews.." public, non-spoiler reviews") or "\nNo public, non-spoiler reviews returned."
        dialog=self:dialog(discoverShort(book.title,75).."\nCommunity reviews"..note,buttons)
    end,function(err) self:discoverError(err) end)
end
function BookBasket:showDiscoverBook(book)
    local title=discoverShort(book.title,85).."\n"..(book.author~="" and discoverShort(book.author,60) or "Author not confirmed")
    if book.year and book.year>0 then title=title.." · "..tostring(book.year) end
    title=title.."\n"..discoverRating(book.rating,book.ratings_count)
    title=title.."\n"..tostring(book.reviews_count or 0).." reviews · Hardcover"
    if book.description and book.description~="" then title=title.."\n\n"..discoverShort(book.description,125) end
    local buttons,dialog={},nil
    if book.has_cover then
        buttons[#buttons+1]=row("View cover",function() self:showDiscoverCover(book) end)
    else
        title=title.."\nCover unavailable"
    end
    if book.description and book.description~="" then
        buttons[#buttons+1]=row("Read synopsis",function() self:discoverText(book.title.." — synopsis",book.description) end)
    end
    buttons[#buttons+1]=row("Community reviews",function() self:showDiscoverReviews(book) end)
    buttons[#buttons+1]=row("Copy title to search",function() self:search(book.title) end)
    if book.author and book.author~="" then
        buttons[#buttons+1]=row("Copy author to search",function() self:search(book.author) end)
        buttons[#buttons+1]=row("Copy title & author to search",function() self:search(book.title.." "..book.author) end)
    end
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog(title,buttons)
end


function BookBasket:downloadBook(book,parent,page)
    self:present(ConfirmBox:new{
        text="Download this EPUB only if you are authorised to obtain it.\n\n"..bookText(book),
        ok_text="Authorised download",
        ok_callback=function() UIManager:nextTick(function() self:downloadQueue({book},parent,page) end) end,
    })
end

local function pageInfo(items,page)
    local pages=math.max(1,math.ceil(#items/PAGE_SIZE))
    page=math.max(1,math.min(page or 1,pages))
    return page,pages
end

-- Basket operations only mutate basket.json, never downloaded files.
local function basketIdentity(book)
    if book.source=="irc" and type(book.key)=="string" and #book.key==64
        and book.key:match("^[0-9a-f]+$") then
        return "irc:"..book.key
    end
    if book.source=="gutenberg" and type(book.id)=="number" and book.id>0
        and book.id==math.floor(book.id) then
        return "gutenberg:"..string.format("%.0f",book.id)
    end
end

function BookBasket:confirmBasketRemoval(books,on_removed)
    if self.activeJob then self:message("Wait for the current operation."); return end
    if #books==0 then self:message("Select at least one book."); return end
    local ids={}
    for _,book in ipairs(books) do
        local id=basketIdentity(book)
        if not id then self:message("Invalid basket entry. Nothing removed."); return end
        ids[#ids+1]=id
    end
    self:present(ConfirmBox:new{
        text="Remove "..#books.." book(s) from your basket?\n\nDownloaded files and reading history will not be deleted.",
        ok_text="Remove from basket",
        ok_callback=function()
            UIManager:nextTick(function()
                if self.activeJob then self:message("Wait for the current operation."); return end
                local result,e=Backend.run("basket-remove-many",{identities=ids})
                if not result then self:message(e); return end
                on_removed(result.books)
                if result.removed~=#books then
                    self:message("Removed "..result.removed..". Some selected entries were already absent.")
                end
            end)
        end,
    })
end

function BookBasket:showBooks(books,page,is_basket,note)
    if #books==0 and is_basket then self:message("Your basket is empty."); return end
    local pages
    page,pages=pageInfo(books,page)
    if not is_basket then self.lastPage=page end
    local dialog,buttons
    buttons={}
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#books) do
        local book=books[i]
        buttons[#buttons+1]=row(book.title..(book.server and (" — "..book.server) or ""),function()
            local details,actions
            actions={}
            if not is_basket then
                actions[#actions+1]=row("Add to basket",function()
                    local result,e=Backend.run("basket-add",book)
                    if not result then self:message(e); return end
                    self:dismiss(details)
                    self:message("Saved to basket ("..#result.." books)")
                end)
            else
                if book.source=="irc" and book.format=="epub" then
                    actions[#actions+1]=row("Download EPUB",function()
                        self:dismiss(details)
                        self:downloadBook(book,dialog,page)
                    end)
                end
                actions[#actions+1]=row("Remove from basket",function()
                    self:confirmBasketRemoval({book},function(remaining)
                        self:dismiss(details); self:dismiss(dialog)
                        self:showBooks(remaining,page,true)
                    end)
                end)
            end
            actions[#actions+1]=row("Back",function() self:dismiss(details) end)
            details=self:dialog(bookText(book),actions)
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function()
        self:dismiss(dialog); self:showBooks(books,page-1,is_basket,note)
    end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function()
        self:dismiss(dialog); self:showBooks(books,page+1,is_basket,note)
    end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    if #books>0 then
        buttons[#buttons+1]=row("Multi-select",function() self:selectBooks(books,page,is_basket,nil,dialog) end)
    end
    if not is_basket then
        buttons[#buttons+1]=row("Filter providers",function()
            self:dismiss(dialog)
            self:showProviders(1,function() self.lastPage=1; self:showLastSearch() end)
        end)
        buttons[#buttons+1]=row("My basket",function() self:showBasket() end)
    end
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    local title=(is_basket and "My basket" or "Search results").." ("..#books..", "..page.."/"..pages..")"
    if note then title=title.."\n"..note end
    dialog=self:dialog(title,buttons)
    return dialog
end

function BookBasket:showBasket()
    local d,e=Backend.run("basket")
    if not d then self:message(e); return end
    self:showBooks(d,1,true)
end

-- File operations stay inside the configured BookBasket download directory.
-- Native KOReader metadata/history hooks are used only after explicit consent.
local function joinBookPath(dir,name)
    return dir:gsub("/+$","").."/"..name
end

local function nativeLibrary()
    local ok,refs=pcall(function()
        local fm=require("apps/filemanager/filemanager")
        return {docs=require("docsettings"),history=require("readhistory"),
            collection=require("readcollection"),booklist=require("ui/widget/booklist"),
            fm=fm.instance or fm}
    end)
    if not ok then return nil,"KOReader file-management services are unavailable: "..tostring(refs) end
    if type(refs.docs.updateLocation)~="function" or type(refs.docs.hasSidecarFile)~="function"
        or type(refs.history.updateItem)~="function" or type(refs.collection.updateItem)~="function"
        or type(refs.fm.deleteFile)~="function" then
        return nil,"This KOReader version does not expose the expected file-management services."
    end
    return refs
end

local function callNative(errors,label,fn,...)
    local ok,a=pcall(fn,...)
    if not ok then errors[#errors+1]=label..": "..tostring(a) end
    return ok,a
end

local function trimPath(path)
    if type(path)~="string" then return "" end
    return (path:gsub("^%s+",""):gsub("%s+$",""))
end

function BookBasket:moveDestination()
    if not G_reader_settings then return "" end
    local override=trimPath(G_reader_settings:readSetting("bookbasket_move_destination"))
    if override~="" then return override end
    return trimPath(G_reader_settings:readSetting("home_dir"))
end

function BookBasket:chooseMoveDestination(on_selected)
    local dialog
    local home=G_reader_settings and trimPath(G_reader_settings:readSetting("home_dir")) or ""
    local function save(path,override)
        local d,e=Backend.run("library-destination",{directory=trimPath(path)})
        if not d then return nil,e end
        if G_reader_settings then
            if override then G_reader_settings:saveSetting("bookbasket_move_destination",d.directory)
            else G_reader_settings:delSetting("bookbasket_move_destination") end
            G_reader_settings:flush()
        end
        return function()
            self:dismiss(dialog)
            if on_selected then on_selected(d.directory) end
        end
    end
    local buttons={}
    if home~="" then
        buttons[#buttons+1]=row("Use KOReader home folder",function()
            local done,e=save(home,false)
            if not done then self:message(e);return end
            done()
        end)
    end
    buttons[#buttons+1]=row("Choose another folder",function()
        self:browseFolder(self:moveDestination(),function(path) return save(path,true) end)
    end)
    buttons[#buttons+1]=row("Enter folder path",function()
        self:input("Existing book folder",self:moveDestination(),function(path) return save(path,true) end)
    end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    local current=self:moveDestination()
    dialog=self:dialog("Move destination\n\n"..(current~="" and current or "Home folder not configured")..
        "\n\nChoose the folder where you keep your other books.",buttons,true)
end

local function openInReader(ui,path)
    return ui and ui.document and type(ui.document.file)=="string" and ui.document.file:lower()==path:lower()
end

function BookBasket:currentManagedBook(item)
    if type(lfs.symlinkattributes)~="function" then return nil,"Safe filesystem checks are unavailable" end
    local list,e=Backend.run("library-list")
    if not list then return nil,e end
    for _,b in ipairs(list.books or {}) do
        if b.name==item.name and b.path==item.path then
            if lfs.symlinkattributes(b.path,"mode")~="file" then return nil,"Not a regular file" end
            if openInReader(self.ui,b.path) then return nil,"Close the book in the reader first." end
            return b
        end
    end
    return nil,"Book is no longer in the download folder"
end

local metadataChecks={"hasSidecarFile","findCustomCoverFile","findCustomMetadataFile"}
local function readMetadataFlags(docs,path)
    local flags={}
    for _,method in ipairs(metadataChecks) do
        if type(docs[method])=="function" then
            local ok,found=pcall(docs[method],docs,path)
            if not ok then return nil,"Unable to check reading metadata: "..tostring(found) end
            if found then flags[method]=true end
        end
    end
    return flags
end

function BookBasket:moveManagedBook(item,directory,new_name,on_success,on_failure)
    local book,e=self:currentManagedBook(item)
    if not book then on_failure(e); return end
    local refs,err=nativeLibrary()
    if not refs then on_failure(err); return end
    local s,se=Backend.run("settings")
    if not s then on_failure(se); return end
    local target,te=Backend.run("library-destination",{directory=directory})
    if not target then on_failure(te); return end
    local name=new_name or book.name
    local dst=joinBookPath(target.directory,name)
    if book.path==dst or book.path:lower()==dst:lower() then on_failure("Book is already in that location."); return end
    if lfs.symlinkattributes(dst) then on_failure("A book with that filename already exists. Neither book was changed."); return end
    local before,be=readMetadataFlags(refs.docs,book.path)
    if not before then on_failure(be); return end
    local dest_flags,de=readMetadataFlags(refs.docs,dst)
    if not dest_flags then on_failure(de);return end
    if next(dest_flags) then on_failure("Destination already has reading metadata. Neither book was changed.");return end
    local req={name=book.name,directory=target.directory,new_name=new_name or ""}
    self:runJob("library-copy",req,s.download_timeout_seconds,"Copying and verifying book",function(copy,cancel_requested)
        if copy.source~=book.path or copy.destination~=dst or type(copy.sha256)~="string" then
            on_failure("Unexpected copy result. Original retained."); return
        end
        if cancel_requested then on_failure("Cancelled after verified copy; original and copy retained.");return end
        -- Copy standard KOReader metadata while BOTH book files still exist.
        -- Abort the commit if the metadata cannot be found at the destination.
        local ok,why=pcall(refs.docs.updateLocation,book.path,dst,true)
        if not ok then on_failure("Book copy saved, original retained. Metadata: "..tostring(why));return end
        local after,ae=readMetadataFlags(refs.docs,dst)
        if not after then on_failure("Book copy saved, original retained. "..ae);return end
        for method in pairs(before) do
            if not after[method] then on_failure("Book copy saved, original retained; reading metadata could not be verified.");return end
        end
        req.sha256=copy.sha256
        self:runJob("library-complete",req,s.download_timeout_seconds,"Completing verified move",function(result,stopped)
            -- Native cleanup/migration and KOReader references. Warn rather than
            -- pretending full metadata success if a plugin hook throws.
            local errors={}
            if result.warning then errors[#errors+1]=result.warning end
            callNative(errors,"Reading metadata",refs.docs.updateLocation,book.path,dst,false)
            callNative(errors,"Reading history",refs.history.updateItem,refs.history,book.path,dst)
            callNative(errors,"Collections",refs.collection.updateItem,refs.collection,book.path,dst)
            if type(refs.booklist.resetBookInfoCache)=="function" then
                callNative(errors,"Book cache",refs.booklist.resetBookInfoCache,book.path)
                callNative(errors,"Book cache",refs.booklist.resetBookInfoCache,dst)
            end
            on_success(#errors>0 and table.concat(errors,"\n") or nil,stopped)
        end,function(reason)
            on_failure(tostring(reason).."\nThe verified copy and original may both remain; check the folders.")
        end)
    end,on_failure)
end

local function selectionText(books)
    local names={}
    for i,book in ipairs(books) do
        if i<=6 then names[#names+1]=book.name
        elseif i==7 then names[#names+1]="… and "..(#books-6).." more" end
    end
    return table.concat(names,"\n")
end

function BookBasket:confirmManagedMoves(books,directory,on_start,on_finish,new_name)
    if self.activeJob then self:message("Wait for the current operation.");return end
    if #books==0 or #books>30 then self:message("Select 1–30 books.");return end
    local d,e=Backend.run("library-destination",{directory=directory})
    if not d then
        self:message(e)
        return
    end
    local renaming=type(new_name)=="string"
    local target=renaming and joinBookPath(d.directory,new_name) or d.directory
    self:present(ConfirmBox:new{
        text=(renaming and "Rename this book?" or ("Move "..#books.." book(s) to:"))..
            "\n"..target.."\n\n"..selectionText(books)..
            "\n\nA verified copy is made first. Existing files will not be overwritten.",
        ok_text=renaming and "Rename" or "Move books",
        ok_callback=function()
            UIManager:nextTick(function()
                on_start()
                local n,skips,warnings=0,{},{}
                local index=1
                local function finish(stopped)
                    local report=(renaming and "Renamed: " or "Moved: ")..n.." of "..#books
                    if stopped then report=report.."\nStopped." end
                    for i=1,math.min(#skips,5) do report=report.."\n"..skips[i] end
                    if #skips>5 then report=report.."\nMore files skipped." end
                    for i=1,math.min(#warnings,5) do report=report.."\n"..warnings[i] end
                    on_finish(report)
                end
                local function next_book()
                    if index>#books then finish(false);return end
                    local item=books[index]
                    self:moveManagedBook(item,d.directory,new_name,function(warning,cancelled)
                        n=n+1
                        if warning then warnings[#warnings+1]=warning end
                        index=index+1
                        if cancelled then finish(true);return end
                        UIManager:nextTick(next_book)
                    end,function(reason)
                        local msg=tostring(reason or "Move failed")
                        skips[#skips+1]=item.name..": "..msg
                        index=index+1
                        -- Stop on cancellation or interrupted two-phase operation;
                        -- do not move further books if the user asked to stop.
                        if msg:lower():find("cancel",1,true) or msg:lower():find("deadline",1,true)
                            or msg:find("original retained",1,true) or msg:find("both remain",1,true) then
                            finish(true)
                        else UIManager:nextTick(next_book) end
                    end)
                end
                next_book()
            end)
        end,
    })
end

function BookBasket:requestLibraryMove(books,on_start,on_finish)
    if #books<1 or #books>30 then self:message("Select 1–30 books.");return end
    local destination=self:moveDestination()
    local function move(path)
        self:confirmManagedMoves(books,path,on_start,on_finish)
    end
    if destination=="" then self:chooseMoveDestination(move);return end
    local d=Backend.run("library-destination",{directory=destination})
    if not d then self:chooseMoveDestination(move);return end
    move(d.directory)
end

function BookBasket:confirmLibraryDeletion(books,on_start,on_finish)
    if self.activeJob then self:message("Wait for the current operation.");return end
    if #books<1 or #books>30 then self:message("Select 1–30 books.");return end
    self:present(ConfirmBox:new{
        text="Permanently delete "..#books.." local book(s)?\n\n"..selectionText(books)..
            "\n\nThis removes the actual files, not just their basket entries. Reading data and annotations may also be removed according to KOReader's settings. This cannot be undone.",
        ok_text="Delete permanently",
        ok_callback=function()
            UIManager:nextTick(function()
                local refs,e=nativeLibrary()
                if not refs then self:message(e);return end
                on_start()
                local deleted=0
                local failures={}
                for _,item in ipairs(books) do
                    local book,reason=self:currentManagedBook(item)
                    if not book then failures[#failures+1]=item.name..": "..tostring(reason)
                    else
                        local ok,result=pcall(refs.fm.deleteFile,refs.fm,book.path,true)
                        -- Native delete may throw in a metadata plugin after the
                        -- actual file has gone. Verify via the backend and report.
                        local recorded,re=Backend.run("library-delete-record",{name=book.name})
                        if recorded then
                            deleted=deleted+1
                            if not ok or not result then failures[#failures+1]=book.name..": native cleanup warning ("..tostring(result)..")" end
                        elseif lfs.symlinkattributes(book.path) then
                            failures[#failures+1]=book.name..": "..tostring(ok and "Not deleted" or result)
                        else
                            failures[#failures+1]=book.name..": file no longer visible, but deletion/history could not be verified: "..tostring(re)
                        end
                    end
                end
                local report="Permanently deleted "..deleted.." of "..#books.." books."
                for i=1,math.min(#failures,6) do report=report.."\n"..failures[i] end
                if #failures>6 then report=report.."\nMore warnings omitted." end
                on_finish(report)
            end)
        end,
    })
end

local function displayName(item)
    return item.name:gsub("%.[^.]+$","")
end

function BookBasket:showDownloadedActions(item,data,page,parent)
    local dialog
    local function close()
        self:dismiss(dialog);self:dismiss(parent)
    end
    local function finish(text)
        self:showDownloads(page)
        self:message(text)
    end
    local buttons={}
    if isEPUB(item.path) then buttons[#buttons+1]=row("Open book",function() self:openBook(item.path) end) end
    local custom=G_reader_settings and trimPath(G_reader_settings:readSetting("bookbasket_move_destination"))~=""
    buttons[#buttons+1]=row(custom and "Move to book folder" or "Move to home folder",function()
        self:requestLibraryMove({item},close,finish)
    end)
    if item.clean_name and item.clean_name~=item.name then
        buttons[#buttons+1]=row("Clean filename",function()
            self:confirmManagedMoves({item},data.directory,close,finish,item.clean_name)
        end)
    end
    buttons[#buttons+1]=row("Rename file",function()
        local stem,ext=item.name:match("^(.*)(%.[^.]+)$")
        local suggested = item.clean_name and item.clean_name:match("^(.*)%.[^.]+$") or stem
        self:input("New filename (without "..ext..")",suggested,function(name)
            name=trimPath(name)
            if name=="" or name=="." or name==".." or name:find("[/\\:*?\"<>|%c]") then
                return nil,"Enter a valid filename"
            end
            if name..ext==item.name then return nil,"Filename has not changed" end
            return function() self:confirmManagedMoves({item},data.directory,close,finish,name..ext) end
        end)
    end)
    buttons[#buttons+1]=row("Permanently delete book",function()
        self:confirmLibraryDeletion({item},close,finish)
    end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog(item.name.."\n\n"..(item.clean_name==item.name and "Filename already clean" or "Suggested: "..tostring(item.clean_name)),buttons,true)
end

function BookBasket:selectDownloaded(data,page,parent,chosen)
    chosen=chosen or {}
    local books=data.books or {}
    local pages
    page,pages=pageInfo(books,page)
    local dialog,buttons
    buttons={}
    local function selected()
        local items={}
        for i,b in ipairs(books) do if chosen[i] then items[#items+1]=b end end
        return items
    end
    local function redraw(p)
        self:dismiss(dialog);self:selectDownloaded(data,p or page,parent,chosen)
    end
    local function close()
        self:dismiss(dialog);self:dismiss(parent)
    end
    local function finish(text) self:showDownloads(1);self:message(text) end
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#books) do
        local n=i
        buttons[#buttons+1]=row((chosen[n] and "[x] " or "[ ] ")..displayName(books[n]),function()
            if not chosen[n] and #selected()>=30 then self:message("Select up to 30 books.");return end
            chosen[n]=not chosen[n];redraw()
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() redraw(page-1) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() redraw(page+1) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    buttons[#buttons+1]={
        {text="Select all (max 30)",callback=function()
            chosen={};for i=1,math.min(30,#books) do chosen[i]=true end;redraw()
        end},
        {text="Clear",callback=function() chosen={};redraw() end},
    }
    buttons[#buttons+1]=row("Move selected",function() self:requestLibraryMove(selected(),close,finish) end)
    buttons[#buttons+1]=row("Delete selected",function() self:confirmLibraryDeletion(selected(),close,finish) end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog("Manage downloaded books ("..#selected().." selected, "..page.."/"..pages..")",buttons,true)
end

function BookBasket:showDownloads(page)
    local data,e=Backend.run("library-list")
    if not data then self:message(e);return end
    local entries=data.books or {}
    local pages
    page,pages=pageInfo(entries,page)
    local dialog,buttons
    buttons={}
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#entries) do
        local item=entries[i]
        buttons[#buttons+1]=row(displayName(item),function()
            self:showDownloadedActions(item,data,page,dialog)
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() self:dismiss(dialog);self:showDownloads(page-1) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() self:dismiss(dialog);self:showDownloads(page+1) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    if #entries>0 then
        buttons[#buttons+1]=row("Select books",function() self:selectDownloaded(data,page,dialog) end)
        local custom=G_reader_settings and trimPath(G_reader_settings:readSetting("bookbasket_move_destination"))~=""
        buttons[#buttons+1]=row(custom and "Move all to book folder" or "Move all to home folder",function()
            if #entries>30 then self:selectDownloaded(data,page,dialog);self:message("Select up to 30 books per move.");return end
            self:requestLibraryMove(entries,function() self:dismiss(dialog) end,function(text)
                self:showDownloads(1);self:message(text)
            end)
        end)
    end
    buttons[#buttons+1]=row("Move destination",function()
        self:chooseMoveDestination(function() self:dismiss(dialog);self:showDownloads(page) end)
    end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    local title="Downloaded books ("..#entries..", "..page.."/"..pages..")"
    if #entries==0 then title=title.."\nNo books in the download folder." end
    dialog=self:dialog(title,buttons,true)
end



function BookBasket:showHistory(page)
    local entries,e=Backend.run("history")
    if not entries then self:message(e); return end
    if #entries==0 then self:message("No download history."); return end
    local pages
    page,pages=pageInfo(entries,page)
    local dialog,buttons
    buttons={}
    for n=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#entries) do
        local item=entries[#entries-n+1]
        buttons[#buttons+1]=row(item.title.." ("..item.status..")",function()
            local details,actions
            actions={}
            if item.status=="success" and isEPUB(item.path) then
                actions[#actions+1]=row("Open book",function() self:openBook(item.path) end)
            end
            actions[#actions+1]=row("Back",function() self:dismiss(details) end)
            details=self:dialog(item.title.."\n\n"..item.status.."\n"..(item.at or "")..
                "\n\n"..(item.path or item.error or ""),actions)
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() self:dismiss(dialog); self:showHistory(page-1) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() self:dismiss(dialog); self:showHistory(page+1) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog("Download history ("..page.."/"..pages..")",buttons)
end

function BookBasket:addToMainMenu(menu_items)
    menu_items.bookbasket={
        text=_("BookBasket"),sorting_hint="tools",
        callback=function() self:onBookBasketOpen() end,
    }
end

-- Provider controls are applied locally to the saved catalogue. No new search
-- is sent when a provider is toggled.
function BookBasket:showProviders(page,on_back)
    local state,e=Backend.run("providers")
    if not state then self:message(e); return end
    local items=state.providers or {}
    local pages
    page,pages=pageInfo(items,page)
    local dialog,buttons
    buttons={}
    local function redraw()
        self:dismiss(dialog)
        self:showProviders(page,on_back)
    end
    local function update(action,name)
        if self.activeJob then self:message("Wait for the current operation."); return end
        local d,err=Backend.run("providers-update",{action=action,name=name or ""})
        if not d then self:message(err); return end
        redraw()
    end
    local enabled=0
    for _,item in ipairs(items) do if item.enabled then enabled=enabled+1 end end
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#items) do
        local item=items[i]
        local count=state.query and (" ("..item.count..")") or ""
        buttons[#buttons+1]=row((item.enabled and "[x] " or "[ ] ")..item.name..count,function()
            update("toggle",item.name)
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() self:dismiss(dialog);self:showProviders(page-1,on_back) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() self:dismiss(dialog);self:showProviders(page+1,on_back) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    buttons[#buttons+1]={
        {text="Select all",callback=function() update("all") end},
        {text="Select none",callback=function() update("none") end},
    }
    buttons[#buttons+1]=row("Refresh provider list",function()
        local s,err=Backend.run("settings")
        if not s then self:message(err); return end
        self:runJob("providers-refresh",nil,s.search_timeout_seconds,"Discovering IRC providers",function() redraw() end)
    end)
    buttons[#buttons+1]=row("Back",function()
        self:dismiss(dialog)
        if on_back then on_back() end
    end)
    local title="Providers ("..enabled.."/"..#items..", "..page.."/"..pages..")"
    if state.mode=="all" then title=title.."\nAll providers enabled (including new ones)"
    elseif enabled==0 then title=title.."\nNo providers selected"
    else title=title.."\nSelected providers only" end
    if state.query then title=title.."\nMatches: "..state.query end
    if #items==0 then title=title.."\nRefresh to discover providers." end
    dialog=self:dialog(title,buttons,true)
end

-- Multi-select is retained across pages, with explicit confirmation for a
-- sequential basket transfer. We do not start concurrent IRC requests.
function BookBasket:selectBooks(books,page,is_basket,chosen,parent)
    chosen=chosen or {}
    local pages
    page,pages=pageInfo(books,page)
    local dialog,buttons={},{}
    local function eligible(_) return true end
    local function selection()
        local list={}
        for i,b in ipairs(books) do if chosen[i] and eligible(b) then list[#list+1]=b end end
        return list
    end
    local function redraw(next_page)
        self:dismiss(dialog)
        self:selectBooks(books,next_page or page,is_basket,chosen,parent)
    end
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#books) do
        local index=i
        local b=books[index]
        if eligible(b) then
            buttons[#buttons+1]=row((chosen[index] and "[x] " or "[ ] ")..b.title,function()
                if not is_basket and not chosen[index] and #selection()>=30 then self:message("Select up to 30 books per batch."); return end
                chosen[index]=not chosen[index]
                redraw()
            end)
        end
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() redraw(page-1) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() redraw(page+1) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    local selectors={
        {text="Select page",callback=function()
            local count=#selection()
            for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#books) do
                if eligible(books[i]) and not chosen[i] and (is_basket or count<30) then
                    chosen[i]=true; count=count+1
                end
            end
            redraw()
        end},
    }
    if is_basket then
        selectors[#selectors+1]={text="Select all",callback=function()
            for i=1,#books do chosen[i]=true end
            redraw()
        end}
        buttons[#buttons+1]=selectors
        buttons[#buttons+1]={
            {text="Clear selection",callback=function() chosen={}; redraw() end},
            {text="Remove selected",callback=function()
                self:confirmBasketRemoval(selection(),function(remaining)
                    self:dismiss(dialog)
                    self:dismiss(parent)
                    self:showBooks(remaining,page,true)
                end)
            end},
        }
    else
        selectors[#selectors+1]={text="Clear",callback=function() chosen={}; redraw() end}
        buttons[#buttons+1]=selectors
    end
    buttons[#buttons+1]=row(is_basket and "Download selected" or "Add selected to basket",function()
        local selected=selection()
        if #selected==0 then self:message("Select at least one book."); return end
        if is_basket then
            if #selected>30 then self:message("Select up to 30 books for a download batch."); return end
            for _,book in ipairs(selected) do
                if book.source~="irc" or book.format~="epub" then
                    self:message("Select only downloadable EPUBs for a download batch."); return
                end
            end
            self:present(ConfirmBox:new{
                text="Download "..#selected.." EPUBs sequentially? Continue only if you are authorised to obtain every selected book. The queue retries temporary failures once, continues past ordinary failures, and stops on cancellation or security errors.",
                ok_text="Authorised download",
                ok_callback=function()
                    UIManager:nextTick(function()
                        self:dismiss(dialog)
                        self:downloadQueue(selected,parent,page)
                    end)
                end,
            })
        else
            local result,e=Backend.run("basket-add-many",{books=selected})
            if not result then self:message(e); return end
            self:dismiss(dialog)
            self:message("Saved selection to basket ("..#result.." books total)")
        end
    end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog("Select books ("..#selection().." selected, "..page.."/"..pages..")",buttons,true)
end

-- One transfer at a time. Never advance while cancellation is unconfirmed.
local function queueBar(percent)
    local n=math.floor(math.max(0,math.min(100,percent))/10)
    return "["..string.rep("#",n)..string.rep("-",10-n).."] "..math.floor(percent).."%"
end
local function queueClass(err)
    local s=tostring(err or ""):lower()
    if s:find("did not finish before the deadline",1,true) then return "uncertain" end
    for _,word in ipairs({"certificate","x509","public key","tls","unauthor","verification","pin mismatch"}) do
        if s:find(word,1,true) then return "security" end
    end
    for _,word in ipairs({"timed out","timeout","deadline exceeded","connection reset","unexpected eof","network is unreachable","no route to host","temporary","broken pipe","connection refused"}) do
        if s:find(word,1,true) then return "retry" end
    end
    return "failed"
end
function BookBasket:downloadQueue(books,parent,page)
    if self.activeJob or self.queueState or self.queueBlocked then self:message("Another transfer is active, or a previous transfer did not stop. Restart KOReader before retrying.");return end
    if #books==0 or #books>30 then self:message("Select 1–30 EPUBs per queue.");return end
    local s,e=Backend.run("settings")
    if not s then self:message(e);return end
    local q={index=1,saved=0,existing=0,failed={},skipped=0,warnings={},attempt=0,phase="Preparing",books=books}
    self.queueState=q
    local finish,advance,start,render
    local function live() return self.queueState==q end
    local function settled() return q.saved+#q.failed+q.skipped end
    function finish(reason)
        if not live() then return end
        self.queueState=nil;self.networkPending=nil
        self:dismiss(q.panel)
        if parent then
            local remaining,err=Backend.run("basket")
            if remaining then self:dismiss(parent);if #remaining>0 then parent=self:showBooks(remaining,page,true) else parent=nil end
            else q.warnings[#q.warnings+1]=err or "Could not refresh basket." end
        end
        local title="Download queue\n\nSaved: "..q.saved.." of "..#books.." ("..q.existing.." already present)"..
            "\nFailed: "..#q.failed.." | Skipped: "..q.skipped.." | Not processed: "..(#books-settled())
        if reason then title=title.."\n"..reason end
        if #q.warnings>0 then title=title.."\nWarnings: "..#q.warnings end
        local dialog,buttons=nil,{}
        if #books==1 and q.lastPath and isEPUB(q.lastPath) then
            buttons[#buttons+1]=row("Open book",function() self:openBook(q.lastPath) end)
        end
        if #q.failed>0 or #q.warnings>0 then
            buttons[#buttons+1]=row("Queue details",function()
                local lines={}
                for _,f in ipairs(q.failed) do lines[#lines+1]=f.book.title..": "..connectionSummary(f.err) end
                for _,w in ipairs(q.warnings) do lines[#lines+1]=w end
                local content=table.concat(lines,"\n\n")
                local ok,v=pcall(function() return require("ui/widget/textviewer"):new{title="Queue details",text=content} end)
                if ok then self:present(v) else self:message(content) end
            end)
        end
        if #q.failed>0 and not self.queueBlocked and not q.security then
            buttons[#buttons+1]=row("Retry failed",function()
                local again={}
                for _,f in ipairs(q.failed) do again[#again+1]=f.book end
                self:present(ConfirmBox:new{ text="Retry "..#again.." failed EPUB(s) only if you are authorised to obtain them.",ok_text="Retry",
                    ok_callback=function() UIManager:nextTick(function()
                        self:dismiss(dialog);self:downloadQueue(again,parent,page)
                    end) end})
            end)
        end
        buttons[#buttons+1]=row("Downloaded books",function() self:dismiss(dialog);self:showDownloads(1) end)
        buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
        dialog=self:dialog(title,buttons,true)
    end
    function advance()
        if not live() then return end
        q.index=q.index+1;q.attempt=0;q.intent=nil;q.phase="Preparing";q.percent=0
        if q.index>#books then finish();return end
        UIManager:nextTick(start)
    end
    local function complete(job,result,err)
        if self.activeJob==job then self.activeJob=nil end
        if not live() or q.job~=job then return end
        q.job=nil
        if result then
            q.saved=q.saved+1;q.lastPath=result.path
            if result.existing then q.existing=q.existing+1 end
            if result.warning then q.warnings[#q.warnings+1]=result.warning end
            if s.queue_auto_remove and not result.existing and isEPUB(result.path) then
                local id=basketIdentity(books[q.index])
                if id then
                    local removed,e=Backend.run("basket-remove-many",{identities={id}})
                    if not removed then q.warnings[#q.warnings+1]="Saved but basket entry could not be removed: "..tostring(e) end
                end
            end
            if q.intent=="cancel" then finish("Cancelled after saving current book.");return end
            advance();return
        end
        local class=queueClass(err)
        if class=="uncertain" then
            self.queueBlocked=true
            q.failed[#q.failed+1]={book=books[q.index],err=err}
            finish("Backend stop not confirmed. Restart KOReader and check the transfer before retrying.");return
        end
        if q.intent=="cancel" then finish("Cancelled. Unprocessed books remain in your basket.");return end
        if q.intent=="skip" then q.skipped=q.skipped+1;advance();return end
        if class=="retry" and q.attempt<2 then
            q.phase="Temporary error — retrying in 5 seconds"
            local token={};q.retry=token;render(true)
            UIManager:scheduleIn(5,function() if live() and q.retry==token then q.retry=nil;start() end end)
            return
        end
        q.failed[#q.failed+1]={book=books[q.index],err=err or "Transfer failed"}
        if class=="security" then q.security=true;finish("Stopped for connection security. Check Connection setup.");return end
        advance()
    end
    local function cancelOrSkip(intent)
        if not live() or q.intent then return end
        q.intent=intent
        if q.job then
            local ok,e=q.job:cancel()
            if not ok then q.intent=nil;self:message(e);return end
            q.phase="Stopping current transfer — please wait";render(true)
        else
            self.networkPending=nil;q.retry=nil
            if intent=="cancel" then finish("Cancelled.") else q.skipped=q.skipped+1;advance();render(true) end
        end
    end
    function render(force)
        if not live() then return end
        local p=q.job and q.job:progress() or {}
        local phase=q.intent and q.phase or (p.phase or q.phase)
        local percent=q.percent or 0;local individual=percent>0 and queueBar(percent) or "Waiting for size"
        if p.total and p.total>0 then
            percent=math.min(100,math.max(0,math.floor(10*(p.bytes or 0)/p.total)*10));q.percent=percent;individual=queueBar(percent)
        end
        local overall=100*(settled()+percent/100)/#books
        local title="Download "..q.index.." of "..#books.."\n"..books[q.index].title.."\n"..phase..
            "\nBook: "..individual.."\nQueue processed: "..queueBar(overall)..
            "\nSaved "..q.saved.." | Failed "..#q.failed.." | Skipped "..q.skipped
        if not force and title==q.lastText then return end
        q.lastText=title;self:dismiss(q.panel)
        local buttons={row("Refresh progress",function() render(true) end)}
        if not q.intent then
            buttons[#buttons+1]={{text="Skip current",callback=function() cancelOrSkip("skip") end},{text="Cancel queue",callback=function() cancelOrSkip("cancel") end}}
        end
        q.panel=self:dialog(title,buttons,true)
    end
    function start()
        if not live() then return end
        q.phase="Checking Wi-Fi";q.percent=0;render(true)
        local index=q.index
        self:withNetwork(function()
            if not live() or q.index~=index or q.job then return end
            q.attempt=q.attempt+1;q.phase="Starting transfer"
            local job,err
            job,err=Backend.start("download",{key=books[index].key,authorized=true},s.download_timeout_seconds,function(result,e)
                complete(job,result,e)
            end)
            if not job then q.failed[#q.failed+1]={book=books[index],err=err or "Cannot launch backend"};finish("Could not start transfer.");return end
            q.job=job;self.activeJob=job;render(true)
        end,function(err)
            if live() and q.index==index then finish(err or "Wi-Fi connection not available; remaining books retained.") end
        end)
    end
    local function tick()
        if not live() then return end
        render(false);UIManager:scheduleIn(1,tick)
    end
    q.suspend=function()
        if q.job then cancelOrSkip("cancel") else finish("Paused by device suspend. Remaining books retained.") end
    end
    start();UIManager:scheduleIn(1,tick)
end
-- Check KOReader's own sidecar lookup (including central/hash locations).
-- Never silently rename reading metadata or try to move it ourselves.
local function metadataReason(item,ui)
    local ok,docsettings=pcall(require,"docsettings")
    if not ok or type(docsettings)~="table" or type(docsettings.hasSidecarFile)~="function" then
        return "Reading metadata check unavailable"
    end
    if ui.document and (ui.document.file==item.path or ui.document.file==item.destination) then
        return "Currently open in reader"
    end
    for _,path in ipairs({item.path,item.destination}) do
        local checked,sidecar=pcall(docsettings.hasSidecarFile,docsettings,path)
        if not checked then return "Reading metadata check failed" end
        if sidecar then return "Reading metadata exists" end
    end
end

function BookBasket:showRename(page,items,chosen)
    if self.activeJob then self:message("Wait for the current operation."); return end
    if not items then
        local e
        items,e=Backend.run("rename-plan")
        if not items then self:message(e); return end
        for _,item in ipairs(items) do
            if not item.reason then item.reason=metadataReason(item,self.ui) end
        end
    end
    if #items==0 then self:message("All supported filenames in your download folder are clean."); return end
    chosen=chosen or {}
    local pages
    page,pages=pageInfo(items,page)
    local dialog,buttons
    buttons={}
    local function selection()
        local names={}
        for i,item in ipairs(items) do if chosen[i] and not item.reason then names[#names+1]=item.from end end
        return names
    end
    local function redraw(p)
        self:dismiss(dialog)
        self:showRename(p or page,items,chosen)
    end
    for i=(page-1)*PAGE_SIZE+1,math.min(page*PAGE_SIZE,#items) do
        local index=i
        local item=items[index]
        buttons[#buttons+1]=row((item.reason and "[-] " or chosen[index] and "[x] " or "[ ] ")..item.from,function()
            local detail
            local actions={}
            if not item.reason then
                actions[#actions+1]=row(chosen[index] and "Deselect" or "Select",function()
                    if not chosen[index] and #selection()>=30 then self:message("Select up to 30 filenames per batch."); return end
                    chosen[index]=not chosen[index]; self:dismiss(detail); redraw()
                end)
            end
            actions[#actions+1]=row("Back",function() self:dismiss(detail) end)
            detail=self:dialog("Current:\n"..item.from.."\n\nProposed:\n"..item.to..
                (item.reason and ("\n\nSkipped: "..item.reason) or ""),actions,true)
        end)
    end
    local nav={}
    if page>1 then nav[#nav+1]={text="Previous",callback=function() redraw(page-1) end} end
    if page<pages then nav[#nav+1]={text="Next",callback=function() redraw(page+1) end} end
    if #nav>0 then buttons[#buttons+1]=nav end
    buttons[#buttons+1]={
        {text="Select safe files",callback=function()
            chosen={}
            local count=0
            for i,item in ipairs(items) do
                if not item.reason and count<30 then chosen[i]=true;count=count+1 end
            end
            redraw()
        end},
        {text="Clear",callback=function() chosen={};redraw() end},
    }
    buttons[#buttons+1]=row("Apply selected",function()
        local names=selection()
        if #names==0 then self:message("Select at least one safe filename."); return end
        self:present(ConfirmBox:new{
            text="Clean "..#names.." filename(s)? Existing files are never overwritten. Books with detected reading metadata are skipped. Other apps' path references may need updating.",
            ok_text="Rename files",
            ok_callback=function()
                UIManager:nextTick(function()
                    local checked={}
                    for i,item in ipairs(items) do
                        if chosen[i] and not item.reason then
                            item.reason=metadataReason(item,self.ui)
                            if not item.reason then checked[#checked+1]=item.from end
                        end
                    end
                    if #checked==0 then redraw(); self:message("No safe filenames remain."); return end
                    local s,e=Backend.run("settings")
                    if not s then self:message(e); return end
                    self:runJob("rename-apply",{names=checked},s.download_timeout_seconds,"Cleaning filenames",function(result)
                        self:dismiss(dialog)
                        local report=#result.renamed.." renamed; "..#result.skipped.." skipped."
                        for i,item in ipairs(result.skipped) do
                            if i>5 then report=report.."\nMore skipped files remain in preview.";break end
                            report=report.."\n"..item.from..": "..(item.reason or "Skipped")
                        end
                        self:showRename(1)
                        self:message(report)
                    end)
                end)
            end,
        })
    end)
    buttons[#buttons+1]=row("Back",function() self:dismiss(dialog) end)
    dialog=self:dialog("Clean filenames ("..#selection().." selected, "..page.."/"..pages..")\nTap a file to preview its new name.",buttons,true)
end


return BookBasket

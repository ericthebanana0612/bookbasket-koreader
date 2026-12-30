local json = require("json")
local UIManager = require("ui/uimanager")
local Backend = {}
-- Pass only a fixed device identifier, never a shell path derived from input.
local device_env = ""
local ok, Device = pcall(require, "device")
if ok and type(Device.isKobo)=="function" and Device:isKobo() then
    device_env = "BOOKBASKET_DEVICE=kobo "
elseif ok and type(Device.isKindle)=="function" and Device:isKindle() then
    device_env = "BOOKBASKET_DEVICE=kindle "
end
local source = debug.getinfo(1, "S").source
local plugin_dir = source:match("^@(.*/)")
local binary = plugin_dir .. "bin/bookbasket"
local allowed = {
    version=true, health=true, settings=true, capabilities=true, ["storage-info"]=true,
    ["settings-update"]=true, search=true, basket=true,
    ["basket-add"]=true, ["basket-remove"]=true, ["basket-remove-many"]=true,
    ["irc-check"]=true, ["irc-key-probe"]=true, ["irc-key-approve"]=true, download=true, history=true,
    providers=true, ["providers-update"]=true, ["providers-refresh"]=true,
    ["last-search"]=true, ["basket-add-many"]=true, ["rename-plan"]=true, ["rename-apply"]=true,
    ["library-list"]=true, ["library-destination"]=true, ["library-copy"]=true,
    ["library-complete"]=true, ["library-delete-record"]=true,
    ["discover-status"]=true, ["discover-token-set"]=true, ["discover-disconnect"]=true,
    ["discover-list"]=true, ["discover-cover-cached"]=true, ["discover-cover"]=true,
    ["discover-reviews"]=true,
}
local function quote(value)
    return "'" .. value:gsub("'", "'\\''") .. "'"
end
local function commandLine(command, payload, prefix)
    if not allowed[command] or (command=="discover-token-set" and (payload or prefix)) then return nil, "Unsupported command" end
    local cmd = device_env .. quote(binary) .. " " .. quote(command)
    if prefix then cmd = "BOOKBASKET_JOB_PREFIX=" .. quote(prefix) .. " " .. cmd end
    if payload then
        local ok, encoded = pcall(json.encode, payload)
        if not ok or type(encoded) ~= "string" then return nil, "Cannot encode request" end
        cmd = "printf '%s' " .. quote(encoded) .. " | " .. cmd
    end
    return cmd
end
local function decode(output)
    local ok, response = pcall(json.decode, output)
    if not ok or type(response) ~= "table" then return nil, "Invalid backend response" end
    if response.protocol ~= 1 then return nil, "Incompatible backend protocol" end
    if response.status ~= "success" then return nil, response.error or "Backend error" end
    return response.data
end
local function readFile(path)
    local file = io.open(path, "r")
    if not file then return nil end
    local result = file:read("*a")
    file:close()
    return result
end
function Backend.run(command, payload)
    if command=="discover-token-set" then return nil,"Use private credential input" end
    local cmd, err = commandLine(command, payload)
    if not cmd then return nil, err end
    local proc = io.popen("(" .. cmd .. ") 2>/dev/null", "r")
    if not proc then return nil, "Cannot start backend" end
    local output = proc:read("*a")
    proc:close()
    return decode(output)
end
-- Background protocol: Go writes progress snapshots and watches a cancellation
-- marker. The shell publishes the final stdout atomically. UI polling never waits
-- on a socket or a long-running child process.
function Backend.start(command, payload, timeout, callback)
    if command=="discover-token-set" then return nil,"Use private credential input" end
    local ok, prefix = pcall(os.tmpname)
    if not ok or type(prefix) ~= "string" then return nil, "Cannot create job" end
    os.remove(prefix)
    local cmd, err = commandLine(command, payload, prefix)
    if not cmd then return nil, err end
    local response = prefix .. ".response"
    local part = response .. ".part"
    local result = os.execute("( (" .. cmd .. ") > " .. quote(part) ..
        "; mv -f " .. quote(part) .. " " .. quote(response) ..
        " ) </dev/null >/dev/null 2>&1 &")
    if result ~= true and result ~= 0 then return nil, "Cannot launch backend job" end
    local job = { done=false, cancelled=false }
    function job:progress()
        local content = readFile(prefix .. ".progress")
        if not content then return {phase="Starting"} end
        local success, p = pcall(json.decode, content)
        if success and type(p) == "table" then return p end
        return {phase="Working"}
    end
    function job:cancel()
        if self.done or self.cancelled then return true end
        local file, e = io.open(prefix .. ".cancel", "w")
        if not file then return nil, e end
        local written, write_err = file:write("cancel")
        file:close()
        if not written then return nil, write_err end
        self.cancelled=true
        return true
    end
    local deadline = os.time() + timeout + 20
    local function cleanup()
        os.remove(response)
        os.remove(part)
        os.remove(prefix .. ".progress")
        os.remove(prefix .. ".progress.part")
        os.remove(prefix .. ".cancel")
    end
    local function poll()
        local output = readFile(response)
        if output then
            job.done=true
            cleanup()
            callback(decode(output))
        elseif os.time() >= deadline then
            job:cancel()
            job.done=true
            -- Keep the cancellation marker if the process has not yet stopped.
            callback(nil, "Backend did not finish before the deadline")
        else
            UIManager:scheduleIn(0.5, poll)
        end
    end
    UIManager:scheduleIn(0.5, poll)
    return job
end
-- Credentials must not travel through commandLine's shell arguments.
-- The child reads stdin. Only its token-free JSON response is redirected.
function Backend.runSecret(command, secret)
    if command~="discover-token-set" or type(secret)~="string" then return nil,"Unsupported credential request" end
    local ok,path=pcall(os.tmpname)
    if not ok or type(path)~="string" then return nil,"Cannot prepare credential response" end
    local cmd,err=commandLine(command,nil)
    if not cmd then os.remove(path);return nil,err end
    local proc=io.popen("umask 077; ("..cmd..") > "..quote(path).." 2>/dev/null","w")
    if not proc then os.remove(path);return nil,"Cannot start credential command" end
    local written=proc:write(secret)
    proc:close()
    local output=readFile(path)
    os.remove(path)
    if not written or not output then return nil,"Cannot submit credential" end
    return decode(output)
end

return Backend

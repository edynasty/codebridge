<#
.SYNOPSIS
    CodeBridge Universal Multi-PC MCP Hub — One-Click Windows Installer / Overwrite Updater + Cloudflare Tunnel.

.DESCRIPTION
    Idempotently installs or overwrites codebridge-hub.exe, configures a persistent Windows
    Scheduled Task ("CodeBridgeHub") that starts automatically and restarts on failure,
    optionally configures a Cloudflare Tunnel task ("CodeBridgeHubCF") for Named Tunnel or
    zero-account Quick Tunnel, verifies health via `codebridge-hub.exe doctor`, and mints an
    initial remote_ai Bearer token + PC enrollment code on first install.

    Works both as Administrator (%ProgramData%\CodeBridgeHub, AtStartup) and as standard user
    (%LOCALAPPDATA%\CodeBridgeHub, AtLogon).

.EXAMPLE
    # Zero-account Cloudflare Quick Tunnel (instant https://<random>.trycloudflare.com)
    .\deploy\hub\install-windows.ps1 -CfQuick

.EXAMPLE
    # Permanent Named Cloudflare Tunnel (custom domain, zero public IP)
    .\deploy\hub\install-windows.ps1 -CfToken "eyJh..." -PublicUrl "https://mcp.example.com"

.EXAMPLE
    # Install prebuilt binary (no Go required on target Windows PC/Server)
    .\deploy\hub\install-windows.ps1 -BinaryPath .\dist\hub\codebridge-hub-windows-amd64.exe -CfQuick
#>

[CmdletBinding()]
param(
    [string]$BinaryPath = "",
    [string]$InstallDir = "",
    [string]$Listen = "127.0.0.1:8090",
    [string]$AdminListen = "127.0.0.1:8091",
    [string]$PublicUrl = "",
    [string]$HubName = "CodeBridge Hub",
    [ValidateSet("bearer", "oauth", "both")]
    [string]$AuthMode = "bearer",
    [string]$CfToken = "",
    [switch]$CfQuick,
    [switch]$DisableCf,
    [switch]$AllowComputer,
    [switch]$BehindReverseProxy,
    [switch]$Uninstall,
    [switch]$PurgeData
)

$ErrorActionPreference = "Stop"

function Test-IsAdmin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($id)
    return $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

$IsAdmin = Test-IsAdmin
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
    if ($IsAdmin) {
        $InstallDir = Join-Path $env:ProgramData "CodeBridgeHub"
    } else {
        $InstallDir = Join-Path $env:LOCALAPPDATA "CodeBridgeHub"
    }
}

$BinDir   = Join-Path $InstallDir "bin"
$DataDir  = Join-Path $InstallDir "data"
$LogDir   = Join-Path $InstallDir "logs"
$HubExe   = Join-Path $BinDir "codebridge-hub.exe"
$CfExe    = Join-Path $BinDir "cloudflared.exe"
$HubCmd   = Join-Path $InstallDir "run-hub.cmd"
$CfCmd    = Join-Path $InstallDir "run-cf.cmd"
$CfTokFile = Join-Path $InstallDir "cf-token.txt"
$HubLog   = Join-Path $LogDir "hub.log"
$CfLog    = Join-Path $LogDir "cloudflared.log"

$HubTaskName = "CodeBridgeHub"
$CfTaskName  = "CodeBridgeHubCF"

function Stop-HubTasks {
    param([bool]$IncludeCf = $true)
    if ($IncludeCf) {
        try { Stop-ScheduledTask -TaskName $CfTaskName -ErrorAction SilentlyContinue } catch {}
    }
    try { Stop-ScheduledTask -TaskName $HubTaskName -ErrorAction SilentlyContinue } catch {}

    # Wait briefly and terminate any locked binary running specifically from $BinDir.
    Start-Sleep -Milliseconds 600
    Get-Process -Name "codebridge-hub" -ErrorAction SilentlyContinue | ForEach-Object {
        try {
            if ($_.Path -and ($_.Path -ieq $HubExe)) {
                Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
            }
        } catch {}
    }
    if ($IncludeCf) {
        Get-Process -Name "cloudflared" -ErrorAction SilentlyContinue | ForEach-Object {
            try {
                if ($_.Path -and ($_.Path -ieq $CfExe)) {
                    Stop-Process -Id $_.Id -Force -ErrorAction SilentlyContinue
                }
            } catch {}
        }
    }
    Start-Sleep -Milliseconds 400
}

if ($Uninstall) {
    Write-Host "==> Stopping and removing CodeBridge Hub scheduled tasks..."
    Stop-HubTasks -IncludeCf $true
    Unregister-ScheduledTask -TaskName $CfTaskName -Confirm:$false -ErrorAction SilentlyContinue
    Unregister-ScheduledTask -TaskName $HubTaskName -Confirm:$false -ErrorAction SilentlyContinue
    Remove-Item -Path $HubExe, $HubCmd, $CfCmd, $CfTokFile -Force -ErrorAction SilentlyContinue
    if ($PurgeData) {
        Remove-Item -Path $InstallDir -Recurse -Force -ErrorAction SilentlyContinue
        Write-Host "Removed tasks, binaries, and $InstallDir."
    } else {
        Write-Host "Removed tasks and launcher binaries. Preserved data in $DataDir."
    }
    exit 0
}

if (-not [string]::IsNullOrWhiteSpace($CfToken) -and $CfQuick) {
    throw "Specify either -CfToken or -CfQuick, not both."
}
if (-not [string]::IsNullOrWhiteSpace($CfToken)) {
    if ([string]::IsNullOrWhiteSpace($PublicUrl) -or (-not $PublicUrl.StartsWith("https://", [StringComparison]::OrdinalIgnoreCase))) {
        throw "-PublicUrl https://... is required with -CfToken so HostAndOriginGuard allows your domain."
    }
    $PublicUrl = $PublicUrl.TrimEnd("/")
}

New-Item -ItemType Directory -Path $BinDir, $DataDir, $LogDir -Force | Out-Null

# 1. Build or stage codebridge-hub.exe before stopping the running service.
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$RepoRoot  = Resolve-Path (Join-Path $ScriptDir "..\..")
$TempBin   = Join-Path $env:TEMP ("codebridge-hub-" + [Guid]::NewGuid().ToString("N") + ".exe")

try {
    if (-not [string]::IsNullOrWhiteSpace($BinaryPath)) {
        if (-not (Test-Path $BinaryPath)) {
            throw "Binary not found: $BinaryPath"
        }
        Copy-Item -Path $BinaryPath -Destination $TempBin -Force
    } else {
        $goCmd = Get-Command go -ErrorAction SilentlyContinue
        if (-not $goCmd) {
            throw "Go is not installed. Either install Go or pass -BinaryPath <path-to-codebridge-hub.exe>."
        }
        $Version = "dev"
        try {
            $sha = (git -C $RepoRoot rev-parse --short HEAD 2>$null).Trim()
            if ($sha) { $Version = "0.2.0-$sha" }
        } catch {}
        Write-Host "==> Building codebridge-hub.exe ($Version)..."
        Push-Location $RepoRoot
        try {
            $env:CGO_ENABLED = "0"
            & go build -trimpath -ldflags="-s -w -X main.version=$Version" -o $TempBin ./cmd/hub
            if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
        } finally {
            Pop-Location
        }
    }

    # 2. Stop existing task cleanly, then overwrite binary.
    Stop-HubTasks -IncludeCf ($DisableCf -or $CfQuick -or (-not [string]::IsNullOrWhiteSpace($CfToken)))
    Move-Item -Path $TempBin -Destination $HubExe -Force
} finally {
    if (Test-Path $TempBin) { Remove-Item -Path $TempBin -Force -ErrorAction SilentlyContinue }
}

# 3. Generate Hub launcher script.
$AllowComputerVal = if ($AllowComputer) { "true" } else { "false" }
$BehindProxyVal   = if ($BehindReverseProxy) { "true" } else { "false" }
$HubCmdContent = @"
@echo off
setlocal
set "CODEBRIDGE_HUB_STATE_DIR=$DataDir"
set "CODEBRIDGE_HUB_LISTEN=$Listen"
set "CODEBRIDGE_HUB_ADMIN_LISTEN=$AdminListen"
set "CODEBRIDGE_HUB_NAME=$HubName"
set "CODEBRIDGE_HUB_PUBLIC_URL=$PublicUrl"
set "CODEBRIDGE_HUB_AUTH_MODE=$AuthMode"
set "CODEBRIDGE_HUB_BEHIND_REVERSE_PROXY=$BehindProxyVal"
set "CODEBRIDGE_HUB_SCHEMA_PROFILE=universal"
set "CODEBRIDGE_HUB_ALLOW_COMPUTER=$AllowComputerVal"
"$HubExe" serve >> "$HubLog" 2>&1
"@
Set-Content -Path $HubCmd -Value $HubCmdContent -Encoding ASCII

function Register-PersistentTask {
    param(
        [string]$TaskName,
        [string]$CommandScript,
        [string]$Description
    )
    $action = New-ScheduledTaskAction -Execute "cmd.exe" -Argument "/c `"$CommandScript`""
    if ($IsAdmin) {
        $trigger   = New-ScheduledTaskTrigger -AtStartup
        $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
    } else {
        $trigger   = New-ScheduledTaskTrigger -AtLogOn
        $principal = New-ScheduledTaskPrincipal -UserId $env:USERNAME -LogonType Interactive -RunLevel Limited
    }
    $settings = New-ScheduledTaskSettingsSet `
        -AllowStartIfOnBatteries `
        -DontStopIfGoingOnBatteries `
        -ExecutionTimeLimit ([TimeSpan]::Zero) `
        -RestartCount 999 `
        -RestartInterval (New-TimeSpan -Minutes 1) `
        -MultipleInstances IgnoreNew

    Register-ScheduledTask `
        -TaskName $TaskName `
        -Action $action `
        -Trigger $trigger `
        -Principal $principal `
        -Settings $settings `
        -Description $Description `
        -Force | Out-Null
}

Register-PersistentTask -TaskName $HubTaskName -CommandScript $HubCmd -Description "CodeBridge Universal Multi-PC MCP Hub"
Start-ScheduledTask -TaskName $HubTaskName

# 4. Optional Cloudflare Tunnel companion task.
function Ensure-Cloudflared {
    $existing = Get-Command cloudflared -ErrorAction SilentlyContinue
    if ($existing -and (Test-Path $existing.Source)) {
        return $existing.Source
    }
    if (Test-Path $CfExe) {
        return $CfExe
    }
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "amd64" } else { "amd64" }
    $url = "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-$arch.exe"
    Write-Host "==> Downloading official cloudflared.exe..."
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -Uri $url -OutFile $CfExe -UseBasicParsing
    return $CfExe
}

if ($DisableCf) {
    Unregister-ScheduledTask -TaskName $CfTaskName -Confirm:$false -ErrorAction SilentlyContinue
    Remove-Item -Path $CfCmd, $CfTokFile -Force -ErrorAction SilentlyContinue
} elseif (-not [string]::IsNullOrWhiteSpace($CfToken)) {
    $cfPath = Ensure-Cloudflared
    Set-Content -Path $CfTokFile -Value $CfToken.Trim() -Encoding ASCII -NoNewline
    $cfCmdContent = @"
@echo off
setlocal
set /p TUNNEL_TOKEN=<"$CfTokFile"
"$cfPath" tunnel --no-autoupdate run >> "$CfLog" 2>&1
"@
    Set-Content -Path $CfCmd -Value $cfCmdContent -Encoding ASCII
    Register-PersistentTask -TaskName $CfTaskName -CommandScript $CfCmd -Description "CodeBridge Hub Cloudflare Named Tunnel"
    Start-ScheduledTask -TaskName $CfTaskName
} elseif ($CfQuick) {
    $cfPath = Ensure-Cloudflared
    Remove-Item -Path $CfLog -Force -ErrorAction SilentlyContinue
    $targetUrl = "http://$Listen"
    $cfCmdContent = @"
@echo off
setlocal
"$cfPath" tunnel --no-autoupdate --url $targetUrl --http-host-header localhost >> "$CfLog" 2>&1
"@
    Set-Content -Path $CfCmd -Value $cfCmdContent -Encoding ASCII
    Register-PersistentTask -TaskName $CfTaskName -CommandScript $CfCmd -Description "CodeBridge Hub Cloudflare Quick Tunnel"
    Start-ScheduledTask -TaskName $CfTaskName
}

# 5. Wait for doctor=ok.
Write-Host "==> Waiting for CodeBridge Hub health check..."
$Doctor = $null
for ($i = 0; $i -lt 25; $i++) {
    try {
        $raw = & $HubExe doctor -state-dir $DataDir 2>$null | Out-String
        if ($raw) {
            $parsed = $raw | ConvertFrom-Json
            if ($parsed.status -eq "ok") {
                $Doctor = $parsed
                break
            }
        }
    } catch {}
    Start-Sleep -Seconds 1
}

if (-not $Doctor) {
    Write-Error "CodeBridge Hub failed health check. Inspect log: $HubLog"
    exit 1
}

$EffectiveUrl = if (-not [string]::IsNullOrWhiteSpace($PublicUrl)) { $PublicUrl } else { "http://$Listen" }
if ($CfQuick) {
    Write-Host "==> Waiting for Cloudflare Quick Tunnel URL..."
    for ($i = 0; $i -lt 25; $i++) {
        if (Test-Path $CfLog) {
            $match = Select-String -Path $CfLog -Pattern 'https://[a-z0-9-]+\.trycloudflare\.com' -AllMatches -ErrorAction SilentlyContinue | Select-Object -Last 1
            if ($match -and $match.Matches.Count -gt 0) {
                $EffectiveUrl = $match.Matches[$match.Matches.Count - 1].Value
                break
            }
        }
        Start-Sleep -Seconds 1
    }
}

$TokenPlain = ""
$EnrollCode = ""
if ($Doctor.active_tokens -eq 0) {
    Write-Host "==> First-time setup detected: minting initial AI Bearer token and PC enrollment code..."
    $tokObj = (& $HubExe tokens create -state-dir $DataDir -label initial-ai -scope remote_ai | Out-String) | ConvertFrom-Json
    $TokenPlain = $tokObj.token
    $enrObj = (& $HubExe enroll create -state-dir $DataDir -ttl 30m | Out-String) | ConvertFrom-Json
    $EnrollCode = $enrObj.enrollment_code
}

Write-Host ""
Write-Host "================================================================="
Write-Host " CodeBridge Hub is RUNNING (Windows Scheduled Task)"
Write-Host "================================================================="
Write-Host " Install Dir : $InstallDir"
Write-Host " Base URL    : $EffectiveUrl"
Write-Host " MCP URL     : $EffectiveUrl/mcp"
Write-Host " Legacy SSE  : $EffectiveUrl/sse"
if (-not [string]::IsNullOrWhiteSpace($CfToken)) {
    Write-Host " CF Service  : Point your Cloudflare Tunnel Public Hostname to http://$Listen"
}
if ($TokenPlain) {
    Write-Host ""
    Write-Host " [SHOWN ONCE] Initial AI Bearer Token (remote_ai):"
    Write-Host "   $TokenPlain"
    Write-Host ""
    Write-Host " [VALID 30m] Initial PC Enrollment Code:"
    Write-Host "   $EnrollCode"
    Write-Host ""
    Write-Host " Ready-to-paste Muse / Gemini / Cursor / Claude HTTP MCP JSON:"
    Write-Host @"
{
  "mcpServers": {
    "codebridge": {
      "url": "$EffectiveUrl/mcp",
      "headers": {
        "Authorization": "Bearer $TokenPlain"
      }
    }
  }
}
"@
} else {
    Write-Host ""
    Write-Host " Existing Hub state preserved ($DataDir)."
    Write-Host " Check connected apps : `"$HubExe`" doctor -state-dir `"$DataDir`""
    Write-Host " Mint new AI token    : `"$HubExe`" tokens create -state-dir `"$DataDir`" -label muse -scope remote_ai"
    Write-Host " Pair another PC      : `"$HubExe`" enroll create -state-dir `"$DataDir`""
}
Write-Host "================================================================="

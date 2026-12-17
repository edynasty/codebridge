<#
.SYNOPSIS
    CodeBridge Embedded HTTP MCP — One-Click Cloudflare Tunnel Reflector (Windows).

.DESCRIPTION
    Exposes your local Embedded HTTP MCP (default http://127.0.0.1:8090) over HTTPS
    via Cloudflare Tunnel with zero public IP and zero router port-forwarding.

.EXAMPLE
    # Quick Tunnel (no CF account needed, instant https://<random>.trycloudflare.com/mcp)
    .\deploy\hub\expose-cf.ps1

.EXAMPLE
    # Permanent Named Cloudflare Tunnel (your own custom domain)
    .\deploy\hub\expose-cf.ps1 -Token "eyJh..."
#>

[CmdletBinding()]
param(
    [string]$Url = "http://127.0.0.1:8090",
    [string]$Token = $env:CF_TUNNEL_TOKEN,
    [switch]$SkipCheck
)

$ErrorActionPreference = "Stop"
$Url = $Url.TrimEnd("/")

$cf = Get-Command cloudflared -ErrorAction SilentlyContinue
if (-not $cf) {
    Write-Error "cloudflared is not installed. Install via: winget install Cloudflare.cloudflared"
    exit 1
}

if (-not $SkipCheck) {
    try {
        Invoke-WebRequest -Uri "$Url/healthz" -TimeoutSec 3 -UseBasicParsing | Out-Null
    } catch {
        Write-Error "Local CodeBridge HTTP MCP is not responding at $Url/healthz. Start Embedded HTTP MCP or codebridge-hub first."
        exit 1
    }
}

Write-Host "================================================================="
Write-Host " CodeBridge Cloudflare Tunnel Reflector (Windows)"
Write-Host "================================================================="
Write-Host " Local target : $Url"
if (-not [string]::IsNullOrWhiteSpace($Token)) {
    Write-Host " Mode         : Permanent Named Tunnel"
    Write-Host " Reminder     : 1) Set Public URL to https://<your-domain>"
    Write-Host "                2) Use a 'remote_ai' Bearer token (NOT local_mcp)"
    Write-Host "                3) Point CF Public Hostname service to $Url"
    Write-Host "================================================================="
    & $cf.Source tunnel --no-autoupdate run --token $Token.Trim()
} else {
    Write-Host " Mode         : Cloudflare Quick Tunnel (zero account, temporary HTTPS URL)"
    Write-Host " Host header  : localhost (auto-passes HostAndOriginGuard)"
    Write-Host " Reminder     : Use a 'remote_ai' Bearer token (NOT local_mcp) in Muse/Gemini"
    Write-Host "                MCP endpoint will be: https://<printed-subdomain>.trycloudflare.com/mcp"
    Write-Host "                Legacy SSE endpoint : https://<printed-subdomain>.trycloudflare.com/sse"
    Write-Host "================================================================="
    & $cf.Source tunnel --no-autoupdate --url $Url --http-host-header localhost
}

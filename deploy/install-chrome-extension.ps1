<#
.SYNOPSIS
  CodeBridge Gemini Guardian — Windows one-click Chrome Extension installer / updater / packager.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File deploy\install-chrome-extension.ps1

.EXAMPLE
  irm https://raw.githubusercontent.com/edynasty/codebridge/main/deploy/install-chrome-extension.ps1 | iex
#>
[CmdletBinding()]
param(
  [string]$Dir = "",
  [string]$Version = "",
  [switch]$FromGitHub,
  [string]$Pack = "",
  [switch]$SkipTests,
  [switch]$NoOpen,
  [switch]$Uninstall
)

$ErrorActionPreference = "Stop"

$Repo = if ($env:CODEBRIDGE_GITHUB_REPO) { $env:CODEBRIDGE_GITHUB_REPO } else { "edynasty/codebridge" }
$ExtName = "gemini-auto-allow"
$DefaultDir = Join-Path $env:LOCALAPPDATA "CodeBridge\extensions\$ExtName"
$InstallDir = if ($Dir) { $Dir } elseif ($env:CODEBRIDGE_CHROME_EXT_DIR) { $env:CODEBRIDGE_CHROME_EXT_DIR } else { $DefaultDir }

function Write-Log([string]$Msg) {
  Write-Host "[codebridge-chrome-ext] $Msg"
}

if ($Uninstall) {
  if (Test-Path $InstallDir) {
    Remove-Item -Recurse -Force $InstallDir
    Write-Log "已移除扩展目录: $InstallDir"
    Write-Log "请同步在 Chrome 的 chrome://extensions/ 中点击「移除」。"
  } else {
    Write-Log "目录不存在，无需卸载: $InstallDir"
  }
  exit 0
}

$LocalSrc = ""
if (-not $FromGitHub) {
  $ScriptDir = if ($PSScriptRoot) { $PSScriptRoot } else { "" }
  if ($ScriptDir) {
    $Candidate = Join-Path (Split-Path -Parent $ScriptDir) "extensions\$ExtName"
    if (Test-Path (Join-Path $Candidate "manifest.json")) {
      $LocalSrc = $Candidate
    }
  }
  if (-not $LocalSrc) {
    $CwdCandidate = Join-Path (Get-Location) "extensions\$ExtName"
    if (Test-Path (Join-Path $CwdCandidate "manifest.json")) {
      $LocalSrc = $CwdCandidate
    }
  }
}

$WorkTmp = Join-Path ([System.IO.Path]::GetTempPath()) ("codebridge-chrome-ext-" + [System.Guid]::NewGuid().ToString("N").Substring(0, 8))
New-Item -ItemType Directory -Force -Path $WorkTmp | Out-Null

try {
  $SrcDir = ""
  $SrcLabel = ""

  if ($LocalSrc) {
    $SrcDir = $LocalSrc
    $SrcLabel = "本地仓库 ($LocalSrc)"
  } else {
    $Tag = $Version
    if (-not $Tag -or $Tag -eq "latest") {
      try {
        $Req = [System.Net.HttpWebRequest]::Create("https://github.com/$Repo/releases/latest")
        $Req.Method = "HEAD"
        $Req.AllowAutoRedirect = $false
        $Req.UserAgent = "codebridge-installer"
        $Resp = $Req.GetResponse()
        $Loc = $Resp.Headers["Location"]
        $Resp.Close()
        if ($Loc -match '/releases/tag/([^/?#]+)$') {
          $Tag = $Matches[1]
        }
      } catch {
        $Tag = ""
      }
    }

    if ($Tag) {
      $ZipUrl = "https://github.com/$Repo/releases/download/$Tag/codebridge-gemini-guardian_$Tag.zip"
      $ZipPath = Join-Path $WorkTmp "ext.zip"
      try {
        Invoke-WebRequest -Uri $ZipUrl -OutFile $ZipPath -UseBasicParsing
        $ExtractDir = Join-Path $WorkTmp "extracted"
        Expand-Archive -Path $ZipPath -DestinationPath $ExtractDir -Force
        if (Test-Path (Join-Path $ExtractDir "manifest.json")) {
          $SrcDir = $ExtractDir
        } elseif (Test-Path (Join-Path $ExtractDir "$ExtName\manifest.json")) {
          $SrcDir = Join-Path $ExtractDir $ExtName
        }
        if ($SrcDir) { $SrcLabel = "GitHub Release $Tag" }
      } catch {
        $SrcDir = ""
      }
    }

    if (-not $SrcDir) {
      $Ref = if ($Version -and $Version -ne "latest") { $Version } else { "main" }
      $RepoZip = Join-Path $WorkTmp "repo.zip"
      $RepoUrl = "https://codeload.github.com/$Repo/zip/$Ref"
      Write-Log "从 GitHub ($Ref) 拉取扩展源码..."
      Invoke-WebRequest -Uri $RepoUrl -OutFile $RepoZip -UseBasicParsing
      $RepoExtract = Join-Path $WorkTmp "repo"
      Expand-Archive -Path $RepoZip -DestinationPath $RepoExtract -Force
      $Top = Get-ChildItem -Directory $RepoExtract | Select-Object -First 1
      $Candidate = Join-Path $Top.FullName "extensions\$ExtName"
      if (-not (Test-Path (Join-Path $Candidate "manifest.json"))) {
        throw "下载的仓库中未找到 extensions/$ExtName/manifest.json"
      }
      $SrcDir = $Candidate
      $SrcLabel = "GitHub ($Ref)"
    }
  }

  $Required = @(
    "manifest.json",
    "background\service-worker.js",
    "content\guardian.js",
    "popup\popup.html",
    "popup\popup.css",
    "popup\popup.js",
    "shared\config.js",
    "shared\matcher.js",
    "icons\icon-16.png",
    "icons\icon-48.png",
    "icons\icon-128.png"
  )
  foreach ($RelPath in $Required) {
    if (-not (Test-Path (Join-Path $SrcDir $RelPath))) {
      throw "扩展缺少必要文件: $RelPath"
    }
  }

  $TestFile = Join-Path $SrcDir "tests\matcher.test.mjs"
  if (-not $SkipTests -and (Test-Path $TestFile) -and (Get-Command node -ErrorAction SilentlyContinue)) {
    Write-Log "运行扩展自动化校验 (node --test)..."
    & node --test $TestFile
    if ($LASTEXITCODE -ne 0) { throw "扩展单元测试失败" }
  }

  $StageRoot = Join-Path $WorkTmp "stage"
  $StageDir = Join-Path $StageRoot $ExtName
  New-Item -ItemType Directory -Force -Path $StageDir | Out-Null

  Get-ChildItem -Path $SrcDir -Force | Where-Object { $_.Name -ne "tests" -and $_.Name -ne ".DS_Store" -and $_.Extension -ne ".go" } | ForEach-Object {
    Copy-Item -Path $_.FullName -Destination $StageDir -Recurse -Force
  }

  $Manifest = Get-Content (Join-Path $StageDir "manifest.json") -Raw | ConvertFrom-Json
  $ExtVer = if ($Manifest.version) { $Manifest.version } else { "0.1.0" }

  if ($Pack) {
    $OutZip = if ($Pack -eq "auto") { Join-Path (Get-Location) "dist\codebridge-gemini-guardian_$ExtVer.zip" } else { $Pack }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $OutZip) | Out-Null
    if (Test-Path $OutZip) { Remove-Item -Force $OutZip }
    Compress-Archive -Path $StageDir -DestinationPath $OutZip -Force
    Write-Log "已打包扩展归档: $OutZip"
    exit 0
  }

  $ParentDir = Split-Path -Parent $InstallDir
  New-Item -ItemType Directory -Force -Path $ParentDir | Out-Null
  if (Test-Path $InstallDir) { Remove-Item -Recurse -Force $InstallDir }
  Copy-Item -Path $StageDir -Destination $InstallDir -Recurse -Force

  try {
    Set-Clipboard -Value $InstallDir
    $Copied = $true
  } catch {
    $Copied = $false
  }

  Write-Log "部署成功! 版本: v$ExtVer | 来源: $SrcLabel"
  Write-Log "固定安装目录: $InstallDir"
  if ($Copied) { Write-Log "已将安装目录路径复制到剪贴板。" }
  Write-Host ""
  Write-Host "在 Chrome 中加载（仅首次需选目录，后续升级重跑脚本后点扩展刷新即可）："
  Write-Host "  1. 打开 chrome://extensions/ 并开启右上角「开发者模式」"
  Write-Host "  2. 点击「加载已解压的扩展程序」，粘贴路径："
  Write-Host "     $InstallDir"
  Write-Host ""

  if (-not $NoOpen) {
    Start-Process explorer.exe $InstallDir
  }
} finally {
  Remove-Item -Recurse -Force $WorkTmp -ErrorAction SilentlyContinue
}

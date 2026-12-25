#requires -Version 7.0
[CmdletBinding(DefaultParameterSetName='Build')]
param(
    [Parameter(Mandatory,ParameterSetName='Build')][string]$Destination,
    [string]$Scratch = [IO.Path]::GetTempPath(),
    [Parameter(ParameterSetName='Build')][switch]$Test,
    [Parameter(ParameterSetName='Build')][switch]$LocalPreview,
    [Parameter(Mandatory,ParameterSetName='UI')][switch]$FrontendOnly
)
$ErrorActionPreference='Stop'
$repo=Split-Path $PSScriptRoot
$out=if (!$FrontendOnly) {[IO.Path]::GetFullPath($Destination,$PWD.Path)}
$work=Join-Path ([IO.Path]::GetFullPath($Scratch,$PWD.Path)) ("PMDesktop-"+[guid]::NewGuid().ToString('N'))
if (!$IsWindows -or ($out -and (Test-Path -LiteralPath $out))) {throw '需要 Windows 和全新输出目录'}
foreach ($path in $out,$work) {
    if (!$path) {continue}
    if ($path.StartsWith("$repo\",[StringComparison]::OrdinalIgnoreCase) -or $path -eq $repo) {throw '请使用仓库外目录'}
}
function Assert-DesktopBuild { if ($LASTEXITCODE -ne 0) {throw "桌面构建失败 $LASTEXITCODE"} }
$previous=$env:VITE_PM_DESKTOP,$env:TEMP,$env:TMP
Push-Location $repo
try {
    if (!$FrontendOnly -and ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64')) {throw '当前仅支持 Windows x64 构建'}
    $null=New-Item -ItemType Directory -Path $work
    $env:TEMP=$env:TMP=$work
    # Only copy source files. Never copy node_modules, deployment directories or user data.
    foreach($dir in 'Frontend','Frontend/public','Go','Go/internal/core','Go/internal/clash','Go/cmd/proxymanager','Go/cmd/proxymanager-cli') {
        $target=Join-Path $work $dir
        $null=[IO.Directory]::CreateDirectory($target)
        Get-ChildItem -LiteralPath "$repo/src/$dir" -File | Where-Object {
            $_.Extension -in '.vue','.ts','.css','.svg','.html','.json','.go','.mod','.sum'
        } | Copy-Item -Destination $target
    }
    Set-Location "$work/Frontend"
    npm.cmd ci --no-audit --no-fund --prefer-offline
    Assert-DesktopBuild
    $env:VITE_PM_DESKTOP='1'
    npm.cmd run build -- --outDir ../Go/cmd/proxymanager/assets
    Assert-DesktopBuild
    if ($Test -or $FrontendOnly) {
        Set-Location $work
        $null=New-Item -ItemType Directory -Path tests
        Copy-Item "$repo/tests/desktop.mjs" -Destination tests
        node tests/desktop.mjs
        Assert-DesktopBuild
        if ($FrontendOnly) {return}
    }
    Set-Location "$work/Go"
    go mod download
    Assert-DesktopBuild
    go mod verify
    Assert-DesktopBuild
    $tags='desktop,production,wv2runtime.error'
    # Keep identical compiler flags for tests and packaging so the SDK cache is shared.
    $flags=@('-mod=readonly','-tags',$tags)
    if (!$LocalPreview) {$flags+='-trimpath'}
    if ($Test) {
        go test @flags ./...
        Assert-DesktopBuild
    }
    go build @flags -ldflags '-s -w' -o "$work/proxymanager-cli.exe" ./cmd/proxymanager-cli
    Assert-DesktopBuild
    go build @flags -ldflags '-s -w -H=windowsgui' -o "$work/ProxyManager.exe" ./cmd/proxymanager
    Assert-DesktopBuild
    $null=New-Item -ItemType Directory -Path $out
    Copy-Item -LiteralPath "$work/ProxyManager.exe","$work/proxymanager-cli.exe" -Destination $out
    Copy-Item "$repo/LICENSE","$repo/THIRD_PARTY_NOTICES.md" -Destination $out
    Write-Host "桌面预览构建完成 $out"
} finally {
    Pop-Location
    $env:VITE_PM_DESKTOP,$env:TEMP,$env:TMP=$previous
    if ((Test-Path -LiteralPath $work) -and (Split-Path $work -Leaf) -match '^PMDesktop-[0-9a-f]{32}$' -and [IO.Path]::GetFullPath((Resolve-Path -LiteralPath $work).Path) -eq [IO.Path]::GetFullPath($work)) {
        Remove-Item -LiteralPath $work -Recurse -Force
    }
}

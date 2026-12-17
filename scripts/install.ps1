# Wrapped so a download cut off part way does not parse, and the preferences below stay out of the caller's session.
& {
$ErrorActionPreference = 'Stop'
# Windows PowerShell 5.1 downloads very slowly while drawing a progress bar, and older .NET defaults predate TLS 1.2.
$ProgressPreference = 'SilentlyContinue'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

# The release workflow writes the release's own version here.
$version = 'latest'
if ($env:LBF_VERSION) { $version = $env:LBF_VERSION }
$goroot = Join-Path $env:LOCALAPPDATA 'go'
$go = Join-Path $goroot 'bin\go.exe'
$dir = Join-Path $env:LOCALAPPDATA 'lbf'
$exe = Join-Path $dir 'lbf.exe'

# PROCESSOR_ARCHITECTURE says AMD64 to an emulated PowerShell on Arm64; the registry gives the machine's own.
$native = try { (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment').PROCESSOR_ARCHITECTURE } catch { $null }
if (-not $native) { $native = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE } }
$arch = if ($native -eq 'ARM64') { 'arm64' } else { 'amd64' }

if (-not (Test-Path $go)) {
    if (Test-Path $goroot) { throw "$goroot exists but holds no Go; delete it and run this again." }
    $release = ((Invoke-WebRequest 'https://go.dev/dl/?mode=json' -UseBasicParsing).Content | ConvertFrom-Json) | Select-Object -First 1
    $file = $release.files | Where-Object { $_.os -eq 'windows' -and $_.arch -eq $arch -and $_.kind -eq 'archive' } | Select-Object -First 1
    if (-not $file) { throw "go.dev lists no Go for windows-$arch." }
    Write-Host "Downloading $($release.version) for windows-$arch (about 70 MB)..."
    $tmp = Join-Path $env:TEMP "lbf-go-$([guid]::NewGuid())"
    New-Item -ItemType Directory $tmp | Out-Null
    try {
        $zip = Join-Path $tmp $file.filename
        Invoke-WebRequest "https://go.dev/dl/$($file.filename)" -OutFile $zip -UseBasicParsing
        if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $file.sha256) { throw "the Go download does not match its published checksum; nothing was installed. Try again." }
        tar.exe -xf $zip -C $tmp
        if ($LASTEXITCODE) { throw "could not unpack $zip." }
        Move-Item (Join-Path $tmp 'go') $goroot
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

# Only for this build, so a Go setup of the user's own cannot send lbf.exe elsewhere or need git.
$set = @{ GOENV = 'off'; GOROOT = ''; GOOS = ''; GOARCH = ''; GOBIN = $dir; GOPROXY = 'https://proxy.golang.org'; GOTOOLCHAIN = 'auto'; GOFLAGS = ''; CGO_ENABLED = '0' }
$saved = @{}
foreach ($k in $set.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k, 'Process'); [Environment]::SetEnvironmentVariable($k, $set[$k], 'Process') }
New-Item -ItemType Directory -Force $dir | Out-Null
Write-Host "Building lbf $version (a minute or two the first time)..."
$reported = if ($version -match '^v\d') { $version } else { 'dev' }
$ErrorActionPreference = 'Continue'
try {
    & $go install "-ldflags=-X main.version=$reported" "github.com/ImperialCollegeLondon/lbf-cli/cmd/lbf@$version"
    $failed = $LASTEXITCODE
} finally {
    $ErrorActionPreference = 'Stop'
    foreach ($k in $saved.Keys) { [Environment]::SetEnvironmentVariable($k, $saved[$k], 'Process') }
}
if ($failed) { throw "Go could not build lbf; see the messages above." }

# Defender's block surfaces as an exception from starting the program, or as the file being gone.
$code = 1
$ErrorActionPreference = 'Continue'
try { & $exe version | Out-Host; $code = $LASTEXITCODE } catch { Write-Host $_.Exception.Message }
$ErrorActionPreference = 'Stop'
if ($code -ne 0) {
    # Command Prompt would pick the blocked lbf.exe over an earlier install's lbf.cmd.
    if (Test-Path (Join-Path $dir 'lbf.cmd')) { Remove-Item -Force $exe -ErrorAction SilentlyContinue }
    throw "Windows did not let the newly built $exe run. If Defender showed a notice, note the rule it names and tell whoever set lbf up."
}

# From when lbf was a script: PowerShell would run lbf.ps1 before lbf.exe, which cannot read that sign-in.
foreach ($old in 'lbf.ps1', 'lbf.cmd', 'login-tokens.dat') { Remove-Item -Force (Join-Path $dir $old) -ErrorAction SilentlyContinue }

function Test-OnPath($list) {
    foreach ($p in $list -split ';') {
        if ($p -and [Environment]::ExpandEnvironmentVariables($p).TrimEnd('\') -eq $dir.TrimEnd('\')) { return $true }
    }
    return $false
}

# Read and written raw, so %VAR% entries stay unexpanded and the value stays REG_EXPAND_SZ.
$key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
try {
    $userPath = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    if (-not (Test-OnPath $userPath)) {
        $userPath = $userPath.TrimEnd(';')
        $userPath = if ($userPath) { "$userPath;$dir" } else { $dir }
        $key.SetValue('Path', $userPath, [Microsoft.Win32.RegistryValueKind]::ExpandString)
        # Deleting a variable through .NET broadcasts WM_SETTINGCHANGE, so Explorer gives new terminals the new Path.
        [Environment]::SetEnvironmentVariable('LBF_INSTALL_REFRESH', [NullString]::Value, 'User')
    }
} finally {
    $key.Close()
}
if (-not (Test-OnPath $env:Path)) {
    $env:Path = "$($env:Path.TrimEnd(';'));$dir"
}

$found = Get-Command lbf -ErrorAction SilentlyContinue | Select-Object -First 1
if ($found -and $found.Source -and [IO.Path]::GetDirectoryName($found.Source) -ne $dir) {
    Write-Warning "typing lbf runs $($found.Source), which comes before $dir on your PATH; remove it to use this lbf."
}
Write-Host "Installed to $exe"
Write-Host "Next: lbf login"
}

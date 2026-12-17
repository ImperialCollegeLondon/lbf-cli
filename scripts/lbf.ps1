# What lbf upgrade fetches for installs from when lbf was a script: it moves them to lbf.exe the first time it runs.
$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$base = 'https://github.com/ImperialCollegeLondon/lbf-cli/releases/latest/download'
if ($env:LBF_TEST_INSTALL_FROM) { $base = $env:LBF_TEST_INSTALL_FROM }
Write-Host 'lbf is now a program built on this computer. Installing it...'
try {
    Invoke-Expression ((New-Object Net.WebClient).DownloadString("$base/install.ps1"))
} catch {
    Write-Host "error: $($_.Exception.Message)"
    exit 1
}
Write-Host 'Run lbf login, then your command again.'
exit 1

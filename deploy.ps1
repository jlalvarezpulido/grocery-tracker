# Build, copy to the VM over SSH, and install - in one step.
#
#   .\deploy.ps1 -Target user@192.168.1.50 -Lan 192.168.1.0/24
#   .\deploy.ps1 -Target user@192.168.1.50 -Lan 192.168.1.0/24 -IncludeData     # first deploy: bring local entries
#   .\deploy.ps1 -Target user@192.168.1.50 -IncludeData -ReplaceData            # overwrite VM data (backed up first)
#
# Needs the Windows OpenSSH client (built into Windows 10/11) and openssh-server on the VM.
param(
    [Parameter(Mandatory = $true)][string]$Target,
    [string]$Lan = "",
    [string]$Arch = "amd64",
    [switch]$IncludeData,
    [switch]$ReplaceData,
    [string]$DataPath = ".\dev.db"
)
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

foreach ($cmd in "ssh", "scp") {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        throw "$cmd not found. Install the Windows OpenSSH client: Settings > System > Optional features > 'OpenSSH Client' (or: Add-WindowsCapability -Online -Name OpenSSH.Client~~~~0.0.1.0)"
    }
}
if ($Target -notmatch '^[\w.-]+@[\w.:-]+$') { throw "Target should look like user@192.168.1.50" }
if ($Lan -and $Lan -notmatch '^[\d.]+/\d{1,2}$') { throw "Lan should look like 192.168.1.0/24" }
if ($ReplaceData -and -not $IncludeData) { throw "-ReplaceData needs -IncludeData" }

& .\build.ps1 -Arch $Arch -IncludeData:$IncludeData -DataPath $DataPath

$remote = "/tmp/grocery-deploy-" + (Get-Date -Format "yyyyMMddHHmmss")
Write-Host "`nCopying to ${Target}:$remote ..."
scp -r dist "${Target}:$remote"
if ($LASTEXITCODE -ne 0) { throw "copy failed (is SSH reachable? try: ssh $Target)" }

$installArgs = @($Lan) + $(if ($ReplaceData) { "--replace-data" } else { @() }) | Where-Object { $_ }
$sudo = if ($Target -like "root@*") { "" } else { "sudo " }
$remoteCmd = "${sudo}bash $remote/install.sh $($installArgs -join ' '); rc=`$?; rm -rf $remote; exit `$rc"
Write-Host "Installing on $Target (you may be asked for your sudo password) ..."
ssh -t $Target $remoteCmd
if ($LASTEXITCODE -ne 0) { throw "install failed; see the output above" }

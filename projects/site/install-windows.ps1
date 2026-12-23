& {
    $ErrorActionPreference = 'Stop'
    if (!$IsWindows -or $PSVersionTable.PSVersion -lt [version]'7.4' -or
        [Environment]::OSVersion.Version.Build -lt 22000) {
        throw 'Use PowerShell 7.4 or later on Windows 11.'
    }
    $arch = switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()) {
        'X64'   { 'amd64' }
        'Arm64' { 'arm64' }
        default { throw 'Windows x64 or Arm64 is required.' }
    }

    $release = '@RELEASE@'
    $app = $release.Split('/')[0]
    $base = "https://github.com/michaelckearney/monorepo/releases/download/$release"
    $file = "$app-desktop-windows-$arch.exe"
    $sums = Invoke-RestMethod "$base/SHA256SUMS"
    $entries = @($sums -split '\r?\n' | Where-Object { $_.EndsWith("  $file") })
    if ($entries.Count -ne 1 -or $entries[0] -cnotmatch '^([a-fA-F0-9]{64})  \S+$') {
        throw "Missing, ambiguous or invalid SHA-256 for $file."
    }
    $expected = $Matches[1]
    $dir = Join-Path $env:LOCALAPPDATA "Programs/$app"
    $target = Join-Path $dir "$app.exe"
    $temp = Join-Path $dir ([IO.Path]::GetRandomFileName())
    [IO.Directory]::CreateDirectory($dir) | Out-Null
    try {
        Invoke-WebRequest "$base/$file" -OutFile $temp
        if ((Get-FileHash -LiteralPath $temp -Algorithm SHA256).Hash -ne $expected) {
            throw "SHA-256 verification failed for $file."
        }
        # Preserve Windows security checks for a file downloaded from the Internet.
        Set-Content -LiteralPath $temp -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3"
        [IO.File]::Move($temp, $target, $true)
        Write-Host "Installed $release. Open $target in File Explorer."
    } finally {
        [IO.File]::Delete($temp)
    }
}

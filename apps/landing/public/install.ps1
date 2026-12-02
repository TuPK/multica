# Delegora CLI installer for Windows. It installs `delegora.exe`, then runs
# `delegora setup` to sign in and start the daemon.
#
#   irm https://delegora.io.vn/install.ps1 | iex
#
# The zip and checksums.txt come from the same host over HTTPS. delegora.exe is
# copied only after the zip's SHA-256 matches its checksums.txt entry. The script
# needs no administrator rights: it installs to %LOCALAPPDATA%\Programs\delegora and
# adds that folder to the user PATH.
#
# Environment variables:
#   DELEGORA_DOWNLOAD_BASE_URL  https:// URL that serves the zips and checksums.txt
#                               (default: https://delegora.io.vn/downloads)
#
# Everything runs inside Install-Delegora, which is called last. A truncated
# download therefore defines the function and runs nothing.

function Install-Delegora {
    $ErrorActionPreference = 'Stop'
    # Windows PowerShell 5.1 can default to TLS 1.0/1.1 on older Windows builds.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    # The progress bar makes Invoke-WebRequest very slow in Windows PowerShell 5.1.
    $ProgressPreference = 'SilentlyContinue'

    $baseUrl = 'https://delegora.io.vn/downloads'
    if ($env:DELEGORA_DOWNLOAD_BASE_URL) {
        $baseUrl = $env:DELEGORA_DOWNLOAD_BASE_URL.TrimEnd('/')
    }
    if (-not $baseUrl.StartsWith('https://')) {
        throw "DELEGORA_DOWNLOAD_BASE_URL must be an https:// URL, got: $baseUrl"
    }

    # PROCESSOR_ARCHITEW6432 is set when a 32-bit PowerShell runs on 64-bit Windows.
    $cpu = $env:PROCESSOR_ARCHITECTURE
    if ($env:PROCESSOR_ARCHITEW6432) {
        $cpu = $env:PROCESSOR_ARCHITEW6432
    }
    $arch = switch ($cpu) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "unsupported CPU architecture: $cpu. Supported: AMD64 and ARM64." }
    }

    $name = "delegora-cli-windows-$arch"
    $archive = "$name.zip"
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ('delegora-install-' + [System.Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null

    try {
        $sumsPath = Join-Path $tmp 'checksums.txt'
        $zipPath = Join-Path $tmp $archive

        Write-Host "==> Downloading $archive"
        Invoke-WebRequest -Uri "$baseUrl/checksums.txt" -OutFile $sumsPath -UseBasicParsing
        Invoke-WebRequest -Uri "$baseUrl/$archive" -OutFile $zipPath -UseBasicParsing

        # Each checksums.txt line is "<sha256>  <file name>". Exactly one line must name this archive.
        $expectedList = @(Get-Content -LiteralPath $sumsPath | ForEach-Object {
            if ($_ -match '^([0-9a-fA-F]{64})\s+\*?(\S+)$' -and $Matches[2] -eq $archive) {
                $Matches[1].ToLowerInvariant()
            }
        })
        if ($expectedList.Count -ne 1) {
            throw "checksums.txt does not list exactly one entry for $archive."
        }
        $expected = $expectedList[0]

        $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $zipPath).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            throw "checksum mismatch for $archive: expected $expected, got $actual. Nothing was installed."
        }
        Write-Host '==> Checksum verified'

        Expand-Archive -Path $zipPath -DestinationPath $tmp -Force
        $exeSrc = Join-Path $tmp "$name\delegora.exe"
        if (-not (Test-Path -LiteralPath $exeSrc)) {
            throw "$archive does not contain $name\delegora.exe."
        }

        $installDir = Join-Path $env:LOCALAPPDATA 'Programs\delegora'
        New-Item -ItemType Directory -Force -Path $installDir | Out-Null
        $exeDst = Join-Path $installDir 'delegora.exe'
        try {
            Copy-Item -LiteralPath $exeSrc -Destination $exeDst -Force
        } catch {
            # Windows locks a running executable. The daemon runs from this path.
            throw "could not replace $exeDst. If the Delegora daemon is running, stop it with 'delegora daemon stop' and run this script again. ($($_.Exception.Message))"
        }
        Write-Host "==> Installed $exeDst"

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $pathEntries = @()
        if ($userPath) {
            $pathEntries = @($userPath -split ';' | Where-Object { $_ -ne '' })
        }
        $onPath = @($pathEntries | Where-Object { $_.TrimEnd('\') -ieq $installDir.TrimEnd('\') }).Count -gt 0
        if (-not $onPath) {
            $newPath = (@($pathEntries) + $installDir) -join ';'
            [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
            Write-Host "==> Added $installDir to your user PATH. Open a new terminal to run 'delegora' by name."
        }

        Write-Host '==> Running delegora setup'
        & $exeDst setup
        if ($LASTEXITCODE -ne 0) {
            throw "delegora setup exited with status $LASTEXITCODE. Run '$exeDst setup' to try again."
        }
        Write-Host '==> Done.'
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}

Install-Delegora

[CmdletBinding()]
param(
    [string]$Path = ".\.env",
    [switch]$Quiet
)

$resolved = Resolve-Path -LiteralPath $Path -ErrorAction Stop
$loaded = 0
$lineNumber = 0

foreach ($rawLine in Get-Content -LiteralPath $resolved) {
    $lineNumber++
    $line = $rawLine.Trim()

    if ($line.Length -eq 0 -or $line.StartsWith("#")) {
        continue
    }

    if ($line.StartsWith("export ")) {
        $line = $line.Substring(7).Trim()
    }

    $parts = $line -split "=", 2
    if ($parts.Count -ne 2) {
        throw "Invalid .env syntax at line $lineNumber. Expected KEY=VALUE."
    }

    $name = $parts[0].Trim()
    if ($name -notmatch "^[A-Za-z_][A-Za-z0-9_]*$") {
        throw "Invalid environment variable name at line $lineNumber."
    }

    $value = $parts[1].Trim()
    if (($value.StartsWith('"') -and $value.EndsWith('"')) -or ($value.StartsWith("'") -and $value.EndsWith("'"))) {
        $value = $value.Substring(1, $value.Length - 2)
    }

    [Environment]::SetEnvironmentVariable($name, $value, "Process")
    $loaded++
}

if (-not $Quiet) {
    Write-Host "Loaded $loaded environment variable(s) from $resolved"
}

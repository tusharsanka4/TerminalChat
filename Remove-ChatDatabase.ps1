# Permanently delete only this project's old PostgreSQL container and chat data.
$ErrorActionPreference = 'Stop'
$dockerCommand = Get-Command docker -ErrorAction SilentlyContinue
if (-not $dockerCommand) {
    throw 'Docker was not found. Start/install Docker Desktop and run this script from a terminal where docker works.'
}
& docker info --format '{{.ServerVersion}}'
if ($LASTEXITCODE -ne 0) { throw 'Docker is not running or is inaccessible.' }

$containers = @(& docker container ls -aq --filter 'label=com.docker.compose.project=websocket-proj' --filter 'label=com.docker.compose.service=db')
if ($LASTEXITCODE -ne 0) { throw 'Could not inspect database containers.' }
foreach ($container in $containers) {
    if (-not [string]::IsNullOrWhiteSpace($container)) {
        & docker container rm --force $container
        if ($LASTEXITCODE -ne 0) { throw 'Could not remove database container.' }
    }
}

$volumes = @(& docker volume ls -q --filter 'label=com.docker.compose.project=websocket-proj' --filter 'label=com.docker.compose.volume=chat_data')
if ($LASTEXITCODE -ne 0) { throw 'Could not inspect chat data volumes.' }
foreach ($volume in $volumes) {
    if (-not [string]::IsNullOrWhiteSpace($volume)) {
        & docker volume rm $volume
        if ($LASTEXITCODE -ne 0) { throw 'Could not remove chat data volume.' }
    }
}
Write-Host 'Old chat database containers and data volumes are absent. Cleanup complete.'

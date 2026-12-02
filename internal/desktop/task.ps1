$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$taskName = $env:RESETWATCH_TASK_NAME + '-' + $identity.User.Value
$taskPath = '\'
$owner = 'ResetWatch desktop reminders for the current user'

function Find-ResetWatchTask {
    Get-ScheduledTask -TaskPath $taskPath | Where-Object { $_.TaskName -eq $taskName }
}

try {
    $task = Find-ResetWatchTask
    if ($task -and $task.Description -ne $owner) {
        throw 'A task with the same name already exists and is not owned by ResetWatch.'
    }

    switch ($env:RESETWATCH_TASK_OPERATION) {
        'install' {
            $action = New-ScheduledTaskAction -Execute $env:RESETWATCH_TASK_EXE -Argument $env:RESETWATCH_TASK_ARGS -WorkingDirectory (Split-Path -LiteralPath $env:RESETWATCH_TASK_EXE)
            $trigger = New-ScheduledTaskTrigger -AtLogOn -User $identity.Name
            $principal = New-ScheduledTaskPrincipal -UserId $identity.Name -LogonType Interactive -RunLevel Limited
            $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
            if ($task.State -eq 'Running') {
                Stop-ScheduledTask -InputObject $task
            }
            Register-ScheduledTask -TaskName $taskName -TaskPath $taskPath -Description $owner -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
            Start-ScheduledTask -TaskName $taskName -TaskPath $taskPath
            $task = Find-ResetWatchTask
        }
        'uninstall' {
            if ($task) {
                if ($task.State -eq 'Running') {
                    Stop-ScheduledTask -InputObject $task
                }
                Unregister-ScheduledTask -InputObject $task -Confirm:$false
                $task = $null
            }
        }
        'status' {}
        default { throw 'Unknown ResetWatch task command.' }
    }

    $status = @{ state = ''; lastResult = 0 }
    if ($task) {
        $status.state = [string]$task.State
        $status.lastResult = [long](Get-ScheduledTaskInfo -InputObject $task).LastTaskResult
    }
    ConvertTo-Json -InputObject $status -Compress
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}

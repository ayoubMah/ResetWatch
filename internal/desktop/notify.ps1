$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)

try {
    if (-not [Environment]::UserInteractive) {
        throw 'An interactive Windows desktop is required.'
    }

    $appId = 'ResetWatch.Desktop'
    $appKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('SOFTWARE\Classes\AppUserModelId\' + $appId)
    try {
        $appKey.SetValue('DisplayName', 'ResetWatch')
        $appKey.SetValue('IconUri', $env:RESETWATCH_TOAST_ICON)
        # A stub activator lets Windows retain protocol-action notifications.
        $appKey.SetValue('CustomActivator', '{5DB7608B-BEFC-46F2-9188-6A098E6C19EB}')
    } finally {
        $appKey.Dispose()
    }

    $null = [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime]
    $null = [Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType=WindowsRuntime]
    $null = [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType=WindowsRuntime]
    $document = [Windows.Data.Xml.Dom.XmlDocument]::new()
    $document.LoadXml($env:RESETWATCH_TOAST_XML)
    $toast = [Windows.UI.Notifications.ToastNotification]::new($document)
    $toast.Tag = $env:RESETWATCH_TOAST_TAG
    if ($env:RESETWATCH_TOAST_EXPIRES) {
        $toast.Group = 'deadline'
        $toast.ExpirationTime = [DateTimeOffset]::Parse($env:RESETWATCH_TOAST_EXPIRES, [Globalization.CultureInfo]::InvariantCulture)
    } else {
        $toast.Group = 'test'
    }
    [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)
} catch {
    [Console]::Error.WriteLine($_.Exception.Message)
    exit 1
}

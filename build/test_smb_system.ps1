Stop = 'Continue'
'BEGIN ' + (Get-Date) | Set-Content 'd:\project\hyperv_nodax\build\test_smb_system.log'
try {
  System.Security.SecureString = ConvertTo-SecureString '159357ZSExsq!@' -AsPlainText -Force
  System.Management.Automation.PSCredential = New-Object System.Management.Automation.PSCredential('dblack',System.Security.SecureString)
  New-PSDrive -Name SYSZ -PSProvider FileSystem -Root '\\192.168.1.2\home' -Credential System.Management.Automation.PSCredential -ErrorAction Stop | Out-Null
  'MOUNT_OK' | Add-Content 'd:\project\hyperv_nodax\build\test_smb_system.log'
  Get-ChildItem 'SYSZ:\' | Select-Object -First 5 | Out-String | Add-Content 'd:\project\hyperv_nodax\build\test_smb_system.log'
} catch {
  ('ERR: ' + .Exception.Message) | Add-Content 'd:\project\hyperv_nodax\build\test_smb_system.log'
  if (.Exception -is [System.ComponentModel.Win32Exception]) { ('WIN32:' + .Exception.NativeErrorCode) | Add-Content 'd:\project\hyperv_nodax\build\test_smb_system.log' }
}
Remove-PSDrive -Name SYSZ -Force -ErrorAction SilentlyContinue
'END ' + (Get-Date) | Add-Content 'd:\project\hyperv_nodax\build\test_smb_system.log'

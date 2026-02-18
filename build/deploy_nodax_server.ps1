$ErrorActionPreference = 'Stop'
Stop-Service -Name 'NODAXHyperVBorg' -Force
Start-Sleep -Seconds 2
Copy-Item 'd:\project\hyperv_nodax\build\bin\nodax-server.exe' 'C:\Program Files\Nodax\nodax-server.exe' -Force
Start-Service -Name 'NODAXHyperVBorg'
(Get-FileHash 'C:\Program Files\Nodax\nodax-server.exe' -Algorithm SHA256).Hash | Out-File 'd:\project\hyperv_nodax\build\deploy_hash.txt' -Force

@echo off
chcp 65001 >nul
title Star Typing - Go
cd /d "%~dp0"
start "" /min powershell -NoProfile -WindowStyle Hidden -Command "for($i=0;$i -lt 120;$i++){try{Invoke-WebRequest -UseBasicParsing http://127.0.0.1:8090/ -TimeoutSec 2|Out-Null;Start-Process http://127.0.0.1:8090/;break}catch{Start-Sleep 1}}"
"%~dp0startyping.exe"
pause

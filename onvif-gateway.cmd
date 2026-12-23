@echo off
setlocal EnableExtensions DisableDelayedExpansion

pushd "%~dp0" || goto startup_failed
if not defined GO2RTC_CONFIG set "GO2RTC_CONFIG=./go2rtc.yaml"

if "%GO2RTC_CONFIG%"=="./go2rtc.yaml" goto init_config
if "%GO2RTC_CONFIG%"==".\go2rtc.yaml" goto init_config
goto start_gateway

:init_config
if exist "go2rtc.yaml" goto start_gateway
copy /b /-y "docker\onvif-gateway.example.yaml" "go2rtc.yaml" <nul
if errorlevel 1 goto finish

:start_gateway
call docker compose --project-directory . -f docker/compose.onvif.yaml up -d --build --force-recreate gateway

:finish
set "gateway_exit_code=%errorlevel%"
popd

if not "%gateway_exit_code%"=="0" pause
exit /b %gateway_exit_code%

:startup_failed
pause
exit /b 1

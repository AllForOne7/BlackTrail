@echo off
rem Stops the BlackTrail containers (api and db) and removes them. Data is kept.
rem   Stop.bat          stop; the database and uploads stay for the next start
rem   Stop.bat purge    stop and ALSO delete the database, uploads and .env (asks first)
setlocal
rem The project name is fixed here: a COMPOSE_PROJECT_NAME left in the shell by another project
rem must never point these commands (down -v among them) at somebody else's volumes.
set "COMPOSE_PROJECT_NAME=blacktrail"
cd /d "%~dp0"
title BlackTrail - stop

echo.
echo === BlackTrail: stop ===

docker info >nul 2>&1
if errorlevel 1 (
    echo Docker is not running, so there is nothing to stop.
    exit /b 0
)

rem Without .env compose cannot read the file; stopping needs no real passwords.
if exist .env goto have_env
set "BLACKTRAIL_DB_OWNER_PASSWORD=unused"
set "BLACKTRAIL_DB_APP_PASSWORD=unused"
:have_env
rem Only needed to read compose.yml; never used to start anything.
if not defined BLACKTRAIL_ANSWER_KEY set "BLACKTRAIL_ANSWER_KEY=unused"

if /i "%~1"=="purge" goto purge

docker compose down --remove-orphans
if errorlevel 1 goto fail
echo Stopped. The data is kept; Start.bat brings everything back.
ping -n 4 127.0.0.1 >nul
exit /b 0

:purge
echo This deletes ALL data of the project "%COMPOSE_PROJECT_NAME%": accounts, sessions, uploads, and the
echo .env file with the key of the answers. A copy in backups\ cannot check the answers again
echo without that key: keep it somewhere else first (scripts/backup.sh does not save it).
set /p "OK=Type YES to continue: "
if not "%OK%"=="YES" (
    echo Cancelled.
    exit /b 0
)
docker compose down -v --remove-orphans
if errorlevel 1 goto fail
if exist .env del /q .env
echo Stopped. Data and .env deleted; Start.bat will set everything up again.
ping -n 4 127.0.0.1 >nul
exit /b 0

:fail
echo.
echo Stop failed. See the messages above.
pause
exit /b 1

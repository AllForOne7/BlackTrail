@echo off
rem Starts BlackTrail from scratch: .env, image build, migrations, containers, browser.
rem Needs only Docker Desktop. Safe to run again: existing data and .env are kept.
setlocal
rem The project name is fixed here: a COMPOSE_PROJECT_NAME left in the shell by another project
rem must never point these commands (down -v among them) at somebody else's volumes.
set "COMPOSE_PROJECT_NAME=blacktrail"
cd /d "%~dp0"
title BlackTrail - start

echo.
echo === BlackTrail: start ===

rem --- 1. Docker must be running (start Docker Desktop if it is not)
docker info >nul 2>&1
if not errorlevel 1 goto docker_ok
set "DD=%ProgramFiles%\Docker\Docker\Docker Desktop.exe"
if not exist "%DD%" goto no_docker
echo Docker is not running. Starting Docker Desktop, please wait...
start "" "%DD%"
set /a tries=0
:wait_docker
set /a tries+=1
if %tries% gtr 60 goto no_docker
ping -n 4 127.0.0.1 >nul
docker info >nul 2>&1
if errorlevel 1 goto wait_docker
:docker_ok
echo [1/5] Docker is running.

rem --- 2. .env with random database passwords (never printed, never committed)
if exist .env goto env_ok
docker volume inspect blacktrail_blacktrail_db >nul 2>&1
if errorlevel 1 goto make_env
echo.
echo The database volume exists, but .env is missing: new passwords would not fit it.
echo Restore .env, or delete the old data with:  Stop.bat purge
goto fail
:make_env
call :makeenv
if errorlevel 1 goto fail
echo [2/5] Created .env with new random passwords.
goto env_done
:env_ok
echo [2/5] Found .env.
rem An older .env has no key for the answers: add one (it must never change afterwards, or stored answers stop matching).
findstr /b /c:"BLACKTRAIL_ANSWER_KEY=" .env >nul 2>&1
if not errorlevel 1 goto env_done
powershell -NoProfile -Command "$b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); Add-Content -Encoding ascii .env ("`nBLACKTRAIL_ANSWER_KEY=" + (-join ($b | ForEach-Object { $_.ToString('x2') })))"
if errorlevel 1 goto fail
echo       Added BLACKTRAIL_ANSWER_KEY to .env.
:env_done

rem --- 3. A copy of the data first, then the migrations: a migration has no way back.
rem Without a good copy nothing is changed. A first start has no data and needs none.
docker volume inspect blacktrail_blacktrail_db >nul 2>&1
if errorlevel 1 goto migrate
echo [3/5] Saving a copy of the database before the migrations...
if not exist backups mkdir backups
docker compose up -d --wait db
if errorlevel 1 goto fail
for /f %%t in ('powershell -NoProfile -Command "[DateTime]::UtcNow.ToString('yyyyMMddTHHmmssZ')"') do set "STAMP=%%t"
set "COPY=backups\pre-migrate-%STAMP%.dump"
docker compose exec -T db pg_dump -U blacktrail_owner -d blacktrail -Fc > "%COPY%"
if errorlevel 1 goto fail_copy
docker compose exec -T db pg_restore --list < "%COPY%" >nul
if errorlevel 1 goto fail_copy
for %%f in ("%COPY%") do if %%~zf lss 1000 goto fail_copy
echo       Saved %COPY% (the database only; scripts/backup.sh makes a full copy with the files).
:migrate
rem The schema owner password is used only for this one run.
echo       Building the image and applying migrations...
docker compose -f compose.yml -f compose.migrate.yml run --build --rm api migrate
if errorlevel 1 goto fail

rem --- 4. Start
echo [4/5] Starting the containers...
docker compose up -d --build
if errorlevel 1 goto fail

rem --- 5. Wait until the site answers, then open it
echo [5/5] Waiting for the site...
set /a tries=0
:wait_site
set /a tries+=1
if %tries% gtr 60 goto fail_site
curl.exe -fs -o nul http://localhost:8000/healthz
if not errorlevel 1 goto site_up
ping -n 3 127.0.0.1 >nul
goto wait_site
:site_up
echo.
echo BlackTrail is running: http://localhost:8000
echo To stop it, run Stop.bat
echo First administrator:  docker compose run --rm api admin create YourHandle
if not defined BT_NO_BROWSER start "" "http://localhost:8000"
ping -n 4 127.0.0.1 >nul
exit /b 0

:no_docker
echo.
echo Docker Desktop is not installed or did not start. Install it and run this file again.
goto fail

:fail_copy
echo.
echo The copy of the database could not be made. The update is stopped and nothing was changed.
if exist "%COPY%" del /q "%COPY%"
goto fail

:fail_site
echo.
echo The site did not answer in time. Recent log of the application:
docker compose logs --tail 30 api
goto fail

:fail
echo.
echo Start failed. See the messages above.
pause
exit /b 1

:makeenv
powershell -NoProfile -Command "function S { $b = New-Object byte[] 24; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); -join ($b | ForEach-Object { $_.ToString('x2') }) }; function S2 { $b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); -join ($b | ForEach-Object { $_.ToString('x2') }) }; ('BLACKTRAIL_DB_OWNER_PASSWORD=' + (S)), ('BLACKTRAIL_DB_APP_PASSWORD=' + (S)), ('BLACKTRAIL_ANSWER_KEY=' + (S2)), 'BLACKTRAIL_COOKIE_SECURE=false' | Set-Content -Encoding ascii .env"
exit /b %errorlevel%

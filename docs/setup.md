# Сборка и запуск

Проверенная платформа — Windows 11 AMD64. Для запуска нужен Microsoft Edge WebView2 Runtime. Для разработки установите [Go 1.27.5](https://go.dev/dl/), Wails CLI 2.17.3, [Node.js 24.21.0 LTS](https://nodejs.org/en/download) и npm 12.2.0. Версии Vue, Vite, TypeScript и инструментов проверки типов закреплены в `frontend/package-lock.json`. [Требования Wails v2](https://v2.wails.io/docs/gettingstarted/installation/) · [Установка WebView2 Runtime](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution)

## Подготовка

Из корня проекта в PowerShell выполните:

```powershell
go version
node --version
npm.cmd --version
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.3
$env:PATH = "$(go env GOPATH)\bin;$env:PATH"
wails version
wails doctor
```

Если Go использует отдельный `GOBIN`, добавьте в `PATH` его вместо `GOPATH\bin`. Проверьте, что `wails version` показывает `v2.17.3`. На машине с несколькими версиями Wails первой в `PATH` должна стоять выбранная. При отсутствии WebView2 установите Evergreen Runtime и повторите `wails doctor`. [Как Wails проверяет окружение](https://v2.wails.io/docs/gettingstarted/installation/)

Положите исходные `routes.json`, `stops.json` и готовый `almaty.walk.bin` (ALMWALK3) в корень проекта. Граф создаётся заранее: [препроцессинг](osm-preprocessing.md). Git исключает эти файлы. При запуске из каталога проекта они доступны по рабочему каталогу. При запуске собранного приложения пакет ищет оба JSON и граф рядом с ним. Для своей папки установите `ALMATY_DATA_DIR` на каталог, где находятся оба JSON и граф. [Состав и контрольные суммы](dataset.md)

## Режим разработки

```powershell
$env:CGO_ENABLED = '0'
$env:WAILS_DEV_ALLOWED_HOSTS = 'wails.localhost'
wails dev -devserver 127.0.0.1:34115
```

Wails генерирует bindings, выполняет `npm ci` в `frontend/` и запускает Vite на `127.0.0.1:5173`. В нативном окне доступны загрузка метаданных, запуск реального анализа с одной тестовой целью, прогресс и отмена, получение страницы сетки и маршрутов. Параметр хостов относится к служебному имени локального WebView2. При занятых портах 5173 или 34115 остановите использующий их процесс разработки или согласованно измените Vite-команду и `frontend:dev:serverUrl` в `wails.json`. [Конфигурация проекта Wails](https://v2.wails.io/docs/reference/project-config/) · [Команды Wails](https://v2.wails.io/docs/reference/cli/)

## Сборка для Windows

```powershell
.\scripts\package-windows.ps1
.\build\bin\almaty-transit-scope.exe
```

Сценарий использует Wails 2.17.3, собирает Windows AMD64 executable в `build/bin` и копирует туда исходные `routes.json`, `stops.json` и `almaty.walk.bin`. Для переноса скопируйте executable и все три файла данных в один каталог. На целевой машине нужен WebView2 Runtime.

## Проверки

Для Go-команд используйте CGO_ENABLED=0 (чистый Go-декодер OSM без внешней zlib). Для проверки Go-ядра:

```powershell
go test -count=1 ./internal/...
go vet ./internal/...
go build ./internal/...
```

Для полной проверки с desktop-пакетом сначала соберите ресурсы:

```powershell
wails generate module
Push-Location frontend
npm.cmd ci
npm.cmd run build
Pop-Location
go test -count=1 ./...
go vet ./...
go build ./...
```

Если корневая сборка сообщает об отсутствии `frontend/dist`, выполните команды сборки ресурсов. После изменения публичных DTO и методов повторите `wails generate module` перед проверкой типов. Каталог `frontend/wailsjs` содержит сгенерированные файлы.

```powershell
.\scripts\test-desktop.ps1
go test -run '^$' -bench '^BenchmarkNative$' -benchmem -benchtime=3x -count=2 ./internal/analysis
```

Нативный smoke-тест компилирует отдельный executable с тестовым frontend, проверяет обмен через сгенерированные bindings и завершает процесс через Wails. Он использует оба исходных JSON и отдельный профиль WebView2. При ошибке сценарий выводит каталог журналов. Бенчмарки ядра выполняются на локальном датасете. [Методика и замеры](performance.md)

Реальные проверки OSM маршрутизатора и desktop bridge включаются явно; команды и ресурсные ограничения: [osm-routing.md](osm-routing.md). Нативный smoke в текущем этапе пропущен по указанию пользователя.

## Подложка карты

Тайлы запрашивает native Go-клиент через существующий Wails AssetServer (/map-tiles). Постоянный кэш: os.UserCacheDir()/AlmatyTransitScope/tiles, обычно LOCALAPPDATA/AlmatyTransitScope/tiles на Windows. Новый executable устраняет прямые запросы WebView к OSM; при обновлении закройте прежний процесс и запускайте build/bin/almaty-transit-scope.exe. Перепроцессинг PBF для этого исправления не нужен. Проверки и допущения для точек внутри зданий: [osm-regressions.md](osm-regressions.md).

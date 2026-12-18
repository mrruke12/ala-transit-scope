# Сборка через Docker

Нужен Docker с Linux-контейнерами и BuildKit (Docker Desktop подходит). Go и Node на компьютере устанавливать не требуется. На ARM-компьютере инструменты работают в собственной архитектуре, результат всегда Windows AMD64.

Положите в корень проекта `routes.json`, `stops.json` и `kazakhstan.osm.pbf`. Выгрузку `kazakhstan-latest.osm.pbf` с [Geofabrik](https://download.geofabrik.de/asia/kazakhstan/index.html) переименуйте в `kazakhstan.osm.pbf`. Расширение — `.pbf`.

Из корня проекта выполните:

```sh
docker build --output type=local,dest=dist .
```

Docker установит зависимости, соберёт интерфейс, обработает PBF и скомпилирует приложение. В `dist/` появятся `almaty-transit-scope.exe`, оба JSON и `almaty.walk.bin`. Переносите всю папку и запускайте exe на Windows с установленным WebView2 Runtime. Результат не запускается на Linux или macOS.

Для первой сборки нужен интернет. Препроцессинг требует нескольких гигабайт памяти; выделите Docker не менее 6 ГиБ. Повторные сборки используют кэш Docker. Иконка и Windows-ресурсы Wails в этой кросс-сборке не генерируются.

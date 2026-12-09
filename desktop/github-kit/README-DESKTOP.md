GTA: Selpo — Kamen na Obi Edition (Electron + GitHub Actions Kit)

Как собрать автономный Electron .exe через GitHub Actions:
1. Скопируйте папки `electron/`, `.github/` и файл `electron-builder.yml` в корень репозитория.
2. В `package.json` убедитесь, что `"main": "electron/main.cjs"` добавлено для Electron.
3. Сделайте push в ветку `main` или запустите Workflow `Build Windows EXE (GTA-SELP)` вручную во вкладке Actions.
4. Готовый `GTA-SELP.exe` появится в Artifacts сборки.

Управление в ПК-версии:
- F11: полноэкранный режим
- WASD / Стрелки: передвижение / вождение
- E: взаимодействие / посадка в транспорт
- Пробел / ЛКМ: удар, бросок Камня на Оби, выстрел

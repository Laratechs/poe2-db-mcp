# Third-party content in testdata

`testdata/site/` holds copies of pages, scripts and data from [poe2db.tw](https://poe2db.tw/), saved by `go run ./tools/fixtures` so the tests run offline against real markup. The passive tree JSON is stripped to the fields the tests use. `testdata/golden/` holds this project's rendered output of those pages.

This content is not covered by this repository's MIT license. It belongs to poe2db.tw and, for the game data it describes, to Grinding Gear Games. It is included only as test fixtures. This project is not affiliated with or endorsed by poe2db.tw or Grinding Gear Games.

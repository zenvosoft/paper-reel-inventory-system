# Paper Reel Inventory System

Keeps the stock of a paper reel store by weight: what is left on every part used reel, where it stands, and
which reel to use next. For printers, corrugators, bag makers and other converters.

**Status:** compiled with Go 1.27.5 and checked on Windows on 22 December 2026 by unit tests and an automated
run through its pages, forms and API with test data. It has not been used in production, and no scale, barcode
scanner or label printer has been tested with it. Try it with a few reels of your own first.

## Features

- **Every reel has a number, a weight and a place.** Net kilograms and metres are kept for each reel, with a
  ledger line for every change and the person who made it.
- **Part used reels:** when a reel comes off a machine, the rest is found by scale, by diameter, by the
  counter of the machine, or the reel is empty. Weights that were not measured on the scale are marked.
- **Reading errors stand out.** A reel cannot come back heavier than it went. The paper used is compared with
  the counter, and runs outside your limit are listed on the dashboard.
- **Jobs** need metres of a grade and a width. The application shows the reels that fit, prefers least trim,
  then opened reels, then the oldest, and marks a choice you can reserve.
- **Deliveries** are entered reel by reel or imported from the supplier's CSV list. Each weight is compared
  with the declared one, and a delivery with light reels closes only with a claim number or a remark.
- **Slitting** a reel into narrower ones, with the trim as its own ledger line and a link to the first reel.
- **Damaged layers, holds and checks** of moisture and age, with limits per grade.
- **Locations** with zones and a capacity, and **stock counts** by zone: a reel nobody scanned becomes missing.
- **Labels** with a Code 128 barcode, grade, width, weight and metres.
- **Reports:** stock by grade and width with days of cover, paper used by grade, machine or job, removed
  layers, and the weight ledger. CSV exports.

<!-- included -->
## Included in the application

- Setup page that creates the first administrator with a one-time code from the console
- Users with four roles, password change and an administrator page to manage them
- API tokens with their own role, which can be revoked at any time
- Audit trail of changes, with who, when and what
- Download of a backup of all records from the browser
- Pages that adapt to phones, tablets and wide screens, and a print layout
- One program file with all pages inside: no database server, no Node.js, no Docker, no third-party packages
<!-- /included -->

## Run

Needs Go 1.24 or later. There are no other dependencies.

    go run .

Open http://127.0.0.1:8123. On the first start, the console prints a setup code for creating the
administrator.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `127.0.0.1:8123` | Address to listen on. Use `0.0.0.0:8123` to reach it from other computers |
| `DATA_DIR` | `data` | Folder for the database. Back it up, or use "Download backup" |
| `TLS_CERT`, `TLS_KEY` | empty | Certificate files for HTTPS |
| `COOKIE_SECURE` | empty | Set to `true` behind an HTTPS proxy |

## Set up

1. Check the limits: the weight below which a rest is a stub, the trim you accept, and the scale tolerance.
2. Add grades with their basis weight, suppliers with the agreed weight tolerance, locations and machines.
3. Open a delivery, add or import its reels, weigh them, print the labels and close the delivery.
4. Add a job, reserve the reels, mount them, and take them off with the scale reading.

Enter the reels you already have as one delivery with a note such as "Opening stock".

The list of a supplier is a CSV file. The last three columns can be left out:

    supplier_no,grade,width_mm,net_kg,core_kg,core_mm,diameter_mm
    N3,KL125,2030,800,12,100,1080

## Rules and formulas

- Net = scale reading − core weight. The core weight comes from the reel, so a wrong one shifts every weight.
- Metres = kg × 1,000,000 ÷ (g/m² × width in mm).
- Rest from the diameter = reference weight × (D² − core²) ÷ (reference D² − core²). It assumes that the reel is
  wound evenly. The reference is the last weight that was entered together with a diameter.
- Used = weight when mounted − rest − removed layers. Difference = used ÷ (counter metres × width × g/m²) − 1.
- A job needs metres × (1 + waste ÷ 100), less what has already run.
- A reel is too light when it is below the declared net weight by more than the tolerance of the supplier.
- New reel from slitting = weight × its width ÷ width of the first reel. The remainder is trim.
- Days of cover = free kilograms ÷ average use per calendar day of the last 30 days.
- Value = net tonnes × the cost per tonne of the grade on the day the reel came in.

<!-- pages -->
## Pages

| Page | Address | Lowest role |
|---|---|---|
| Dashboard | `/dashboard` | Viewer |
| Machines | `/floor` | Viewer |
| Reels | `/reels` | Viewer |
| Stock by grade | `/stock` | Viewer |
| Jobs | `/jobs` | Viewer |
| Deliveries | `/deliveries` | Viewer |
| Stock counts | `/counts` | Viewer |
| Paper used | `/usage` | Viewer |
| Weight ledger | `/ledger` | Viewer |
| Locations | `/locations` | Viewer |
| Grades | `/grades` | Viewer |
| Suppliers | `/suppliers` | Viewer |
| Machine list | `/machines` | Store supervisor |
| Limits | `/settings` | Store supervisor |
| Users | `/admin/users` | Administrator |
| API tokens | `/admin/tokens` | Administrator |
| Audit trail | `/admin/audit` | Administrator |
| Download backup | `/admin/backup` | Administrator |
| Public start page | `/` | none |
| Health check | `/healthz` | none |
<!-- /pages -->

## Roles

| Role | Can do |
| --- | --- |
| Viewer | Read everything |
| Reel store operator | Also take in, weigh, move, mount, slit, hold and check reels, manage jobs, start and scan counts |
| Store supervisor | Also manage grades, suppliers, locations, machines and limits, close counts, and take reels off the books |
| Administrator | Also manage users, API tokens, the audit trail and backups |

## API

An administrator creates tokens under "API tokens". An operator token is enough for a scale terminal, a hand
scanner or a machine that reports its counter.

    curl -H "Authorization: Bearer TOKEN" "http://127.0.0.1:8123/api/v1/reels?state=part&min_width=2000"
    curl -H "Authorization: Bearer TOKEN" http://127.0.0.1:8123/api/v1/reels/R000004

    curl -X POST http://127.0.0.1:8123/api/v1/reels/R000004/weigh -H "Authorization: Bearer TOKEN" \
      -d '{"gross_kg":611.5,"diameter_mm":930}'

    curl -X POST http://127.0.0.1:8123/api/v1/reels/R000004/move -H "Authorization: Bearer TOKEN" \
      -d '{"location":"A1"}'

    curl -X POST http://127.0.0.1:8123/api/v1/reels/R000004/mount -H "Authorization: Bearer TOKEN" \
      -d '{"machine":"FL1","job":"J-2"}'

    curl -X POST http://127.0.0.1:8123/api/v1/reels/R000004/off -H "Authorization: Bearer TOKEN" \
      -d '{"method":"scale","gross_kg":242,"metres":3000,"strip_kg":10,"location":"A2"}'

`method` is `scale`, `diameter`, `metres` or `empty`. The number may be ours or the one of the supplier, if it
is unique. A refused request answers 422 with an `error` text. The reel list has 200 reels on a page: use `page`.

<!-- endpoints -->
### All API endpoints

| Method | Address | Lowest role |
|---|---|---|
| GET | `/api/v1/reels` | Viewer |
| GET | `/api/v1/reels/{number}` | Viewer |
| POST | `/api/v1/reels/{number}/weigh` | Reel store operator |
| POST | `/api/v1/reels/{number}/move` | Reel store operator |
| POST | `/api/v1/reels/{number}/mount` | Reel store operator |
| POST | `/api/v1/reels/{number}/off` | Reel store operator |
| GET | `/api/v1/stock` | Viewer |
<!-- /endpoints -->

## Limits

- A rest found by diameter or by the counter is an estimate. Weigh the reel when you can.
- It has no driver for a scale. A terminal or a small program has to send the reading to the API.
- A reel on a machine counts with its weight when it was mounted, until it is taken off.
- The weight is not corrected for moisture, so a reel that dries out also loses kilograms here.
- The suggestion looks at one job at a time. It does not optimise trim over several jobs or widths side by side.
- Purchase orders, invoices and claims are not created. You enter the claim number.
- Slitting cuts the whole reel into new widths. Rewinding a part of the length is not covered.
- One store with one currency.
- One server process per data folder. The database is held in memory, which suits one site.

<!-- zenvosoft -->
## Data and security

- Data is stored in the data folder. Every change is written to disk before it is confirmed, and replayed after a crash.
- Passwords are stored as salted PBKDF2-SHA256 hashes with 600,000 rounds. API tokens are stored as hashes only.
- Sign-in is blocked for a few minutes after repeated wrong passwords, and sessions end after 12 hours.
- Forms are protected against cross-site requests, and pages are sent with a content security policy.
- The server listens on this computer only until you change `ADDR`. Turn on HTTPS before you use it over a network.
- To restore the records, save the backup as `snapshot.json` in an empty data folder and start the application. Files that the application keeps outside its records, where it has any, must be copied separately.

## Project layout

    main.go                 settings and start
    internal/domain/        records, business rules and calculations
    internal/handlers/      pages, forms, CSV exports and JSON API
    internal/platform/      storage, sign-in, audit trail and web server
    ui/templates/           HTML pages
    ui/static/              styles

Build one program file with `go build -trimpath -o bin/ .`

## About Zenvosoft

[Zenvosoft](https://www.zenvosoft.com) provides engineering and technology services for small and medium
businesses, with 20+ years of experience in software, automation and IT projects. We start with the work
your team does today, agree on a measurable result, and hand over code and documentation your team can maintain.

**What we do**

- [AI engineering](https://www.zenvosoft.com/services/ai-solutions)
- [Factory automation](https://www.zenvosoft.com/services/factory-automation)
- [Custom software](https://www.zenvosoft.com/services/custom-software-development)
- [Business automation](https://www.zenvosoft.com/services/business-process-automation)
- [Cloud and DevOps](https://www.zenvosoft.com/services/cloud-devops)
- [Data and analytics](https://www.zenvosoft.com/services/data-engineering-analytics)
- [Managed IT and security](https://www.zenvosoft.com/services/managed-it-cybersecurity)
- [Digital platforms](https://www.zenvosoft.com/services/commerce-digital-platforms)
- [SEO, technical SEO and AEO](https://www.zenvosoft.com/services/seo-technical-seo-aeo)

## Contact

Do you want this application adapted to your site, connected to your machines or ERP, or installed for you?

- Contact page: https://www.zenvosoft.com/contact
- Email: [hello@zenvosoft.com](mailto:hello@zenvosoft.com)
- Website: https://www.zenvosoft.com

## Contributors

Designed, written and maintained by **Zenvosoft**.

Copyright 2026 Zenvosoft.
<!-- /zenvosoft -->

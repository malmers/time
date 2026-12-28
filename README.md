# Time

A self-hosted clock in the spirit of time.is, without ads, cookies or
third-party requests. It shows the exact time, the date and week number, the
time in other cities, and how far off your device's clock is.

## Run

```sh
docker compose up -d --build
```

Then open <http://localhost:8080>. The same command applies any changes you make.

Only the machine itself can reach it by default. To open it to other devices,
change the port in `compose.yaml` to `"8080:8080"`, or put a reverse proxy in
front. The server needs outgoing UDP on port 123 to reach the time servers.

## Run on a server

Every push to `main` builds an image for Intel/AMD and ARM and publishes it as
`ghcr.io/malmers/time`. The server only needs `compose.yaml`. To install or
update, run this next to it:

```sh
docker compose pull && docker compose up -d
```

If the image is private, first run `docker login ghcr.io` with a GitHub token
that has the `read:packages` scope.

## How it works

- The Go server asks four NTP servers for the time and uses the median answer.
  It repeats this every 15 minutes, and when it notices that the system clock
  has jumped, for example after sleep. It never changes the system clock.
- The page asks the server for the time, allows for the network delay, and
  corrects your device's clock by the difference. It checks again every minute.
- Your cities and the 12/24-hour choice are saved in your browser.

## Customize

- **City names:** `customNames` in `static/app.js`. The Stockholm time zone is
  shown as Gothenburg.
- **Default cities:** `cities` in `static/app.js`.
- **Time servers and sync interval:** the top of `ntp.go`.

Link straight to a time zone by adding its name: `http://localhost:8080/#Asia/Tokyo`.

## Test

The tests run on every image build. To run them alone, without installing Go:

```sh
docker run --rm -v "$PWD:/src:ro" -w /src golang:1.26-alpine go test ./...
```

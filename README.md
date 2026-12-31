# TrueSpeed

TrueSpeed is an early Go foundation for native iOS, Android, and macOS network
diagnostics apps. Its local throughput test uses a small helper running on a
computer or NAS on the same network as the device. The helper does not require
an account or a hosted service.

## Run the LAN helper

Build and run the helper in Docker:

```sh
docker build -t truespeed-helper .
docker run --rm -p 8787:8787 truespeed-helper
```

The helper listens on port 8787. On macOS with Docker Desktop, connect from the
phone to the Mac's local network IP on port 8787; the container's printed
addresses are internal to Docker. To use a different port, change the host side
of `-p` and pass `-listen :PORT` to the container.

Allow the helper through the computer's firewall for **private/local networks
only**. Do not forward its port from your router or expose it to the public
internet.

The helper also listens on the port in the `PORT` environment variable when
provided, as expected by Cloud Run. The helper has no user authentication, so
do not expose it publicly without the additional Cloud Run protections below.

## Abuse and spending limits

The download and upload endpoints use an in-memory per-client token bucket:
five transfer requests per minute with a burst of two, at most two concurrent
transfers per client, and at most 16 concurrent transfers per container
instance. Each transfer remains capped at 64 MiB. Requests over the limit get
HTTP 429 and a `Retry-After` header. The mobile app uses one combined upload
and download request that reserves both transfer permits atomically, so a
rate-limited test cannot report only one direction as successful.

The client address defaults to the TCP peer address. If a trusted proxy appends
client/proxy addresses to `X-Forwarded-For`, set `TRUSTED_PROXY_COUNT` to the
number of trusted proxy hops at the right side of that header. Only enable this
when the service is reachable through those trusted proxies; do not trust a
caller-controlled forwarding header.

These in-memory limits apply **per container instance**, not to the whole
Cloud Run service. Before making the service public, also configure a maximum
instance count and billing alerts. For stronger internet-facing protection,
put Cloud Armor rate limiting in front of Cloud Run and prevent clients from
bypassing that load balancer to reach the service URL directly. The request
limit by itself is not a hard cap on Cloud Run spend.

## HTTP endpoints

- `GET /v1/health` checks that the helper is reachable.
- `GET /v1/download?bytes=8388608` streams test data to measure download
  throughput. The default is 8 MiB; requests are limited to 64 MiB.
- `POST /v1/upload` accepts an `application/octet-stream` body up to 64 MiB and
  returns the received byte count and a server-side read rate as JSON. When
  requests pass through a buffering proxy such as Cloud Run, that server-side
  rate may not represent the client's upload time.
- `POST /v1/speed-test?downloadBytes=4194304` accepts an upload body and
  returns the requested number of download test bytes. The response defaults
  to 8 MiB; both directions are capped at 64 MiB. It reserves both transfer
  permits together and is used by the mobile apps to produce an all-or-nothing
  test result.

## Network diagnostics

The native apps show the current connection type and automatically attempt to
refresh Wi-Fi details at startup; the **Refresh Wi-Fi details** button remains
available to refresh them again. The configured server URL is not shown in the
app. The build-time `DATA_SIZE` setting is an integer from 2 to 64 MiB: each
test uploads that many MiB and downloads half as much.
The default is `DATA_SIZE=16`, so the test uploads 16 MiB and downloads 8 MiB
through `POST /v1/speed-test`. Results are decimal Mbps measured by the client
for each direction; the app displays results only when both transfers
complete. A test to a Cloud Run URL measures the phone-to-cloud internet path;
a test to a helper on the same LAN measures the path to that computer.
HTTP 429 responses are shown with the server's retry delay.

Android reports the Wi-Fi SSID, BSSID, and RSSI in dBm when the OS permission is
granted. Android 13 and later use the Nearby devices permission; older versions
use location permission for these Wi-Fi identifiers. The app does not collect
device location.

iOS can report the connection type and, when permitted, the SSID and BSSID. It
requires the Access Wi-Fi Information entitlement and precise-location
authorization; Apple may require enabling the entitlement for the app's
provisioning profile. The app can request the necessary permission on startup;
iOS still requires the user to grant it. The iOS simulator may not provide
SSID/BSSID. iOS does not expose Wi-Fi RSSI to ordinary apps, so no signal
strength value is shown on iOS.

The native macOS target uses CoreWLAN to report the SSID and BSSID. macOS
requires Location Services to be enabled and the user to authorize TrueSpeed;
the app does not collect location coordinates. In Xcode, select the
`TrueSpeedMac` scheme to build and run the macOS app.

For local development, use `http://127.0.0.1:8787` in the iOS Simulator and
`http://10.0.2.2:8787` in the Android Emulator when Docker publishes port 8787
on the development computer. A physical phone needs the computer's LAN IP
instead. The Android debug build allows HTTP for this local testing; use HTTPS
for an internet-facing server.

The helper exposes only health and test-transfer endpoints; it has no account
management or administrative operations. Reachability and response-time checks
to public sites are distinct from a measured internet download speed; an
internet download estimate needs a reliable, known-size remote test file. This
helper measures only the network path to the computer or NAS running it.

## Mobile CI packages

The GitHub Actions workflow in `.github/workflows/mobile-packages.yml` builds
both mobile apps on pushes to `main`, pull requests, and manual runs. Set
the repository variable `SPEEDTEST_SERVER_URL` to bake a server URL into that
build; if unset, the apps use `https://example.invalid`. Optionally set the
repository variable `DATA_SIZE` to an integer MiB value from 2 to 64; it
defaults to `16`. The apps upload `DATA_SIZE` MiB and download half that size.
For local builds, set the Xcode build setting `DATA_SIZE` or pass
`-PDATA_SIZE=16` to Gradle. These settings are configuration, not secrets.

Download the resulting APK and iOS simulator app from the workflow run's
artifacts. Android produces a debug APK. iOS produces an unsigned simulator
app, not an iPhone-installable IPA; creating a device IPA requires Apple
signing credentials and a provisioning profile. These workflows do not upload
anything to Apple Store Connect or Google Play.

On pushes to `main` (and manual runs on `main`), the workflow also builds and
pushes the helper image to Docker Hub for `linux/amd64` and `linux/arm64`. Set
the repository secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`; the token
needs permission to push images. The image is published as
`DOCKERHUB_USERNAME/truespeed:latest` and with a short commit-SHA tag. For
example:

```sh
docker pull YOUR_DOCKERHUB_USERNAME/truespeed:latest
docker run --rm -p 8787:8787 YOUR_DOCKERHUB_USERNAME/truespeed:latest
```

## Development

Run the Go tests in the Go container without installing Go on the host:

```sh
docker build --target test -t truespeed-test .
```

The default image build runs the tests before compiling the helper.

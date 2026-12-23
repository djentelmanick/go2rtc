# ONVIF

## ONVIF Client

[`new in v1.5.0`](https://github.com/AlexxIT/go2rtc/releases/tag/v1.5.0)

The source is not very useful if you already know RTSP and snapshot links for your camera. But it can be useful if you don't.

**WebUI > Add** webpage supports ONVIF autodiscovery. Your server must be on the same subnet as the camera. If you use Docker, you must use "network host".

```yaml
streams:
  dahua1: onvif://admin:password@192.168.1.123
  reolink1: onvif://admin:password@192.168.1.123:8000
  tapo1: onvif://admin:password@192.168.1.123:2020
```

## ONVIF Server

A regular camera has a single video source (`GetVideoSources`) and two profiles (`GetProfiles`).

Go2rtc exposes one video source per channel. A regular stream has one ONVIF profile. A [channel with named profiles](#several-profiles-for-one-channel) exposes them under the same video source.

The ONVIF module does not support Basic authentication. Therefore `/onvif/*` will use the `username` and `password` from the RTSP module. If it is not specified, it will use `username` and `password` from the API module.

ONVIF clients receive video from the RTSP module. The default ONVIF endpoint uses the API module for snapshots.

### Device identification

Set these optional fields in `go2rtc.yaml` to customize identification for the ONVIF device exposed by this go2rtc instance.

```yaml
onvif:
  name: HIKVISION iDS-2CD7A26G0/P-IZHS
  location: ""
  manufacturer: HIKVISION
  model: iDS-2CD7A26G0/P-IZHS
  hardware_id: "88"
  firmware_version: V5.8.60
  serial_number: "iDS-2CD7A26G0/P-IZHS20221105AAWRK82816632"
  onvif_version: "20.06"
```

In **WebUI > config**, edit the YAML in the text editor and apply it with **Save & Restart**. The web interface accepts up to 16 MiB of YAML.

ONVIF Device Manager shows `hardware_id` as **Hardware**, `firmware_version` as **Firmware**, and `serial_number` as **Device ID**.

The default name and model are `go2rtc`, the default location is `github`, and the default hardware ID is `1.00`. Use an empty `location` to omit the location. The firmware defaults to the go2rtc version, and the serial number defaults to the request host and port. The ONVIF version is advertised in device capabilities when configured.

The ONVIF service URI uses the request host, port and scheme. The IP and MAC address come from the local network interface that received the connection, when available. With a reverse proxy or Docker bridge, the reported interface belongs to go2rtc's own network environment.

### Run the gateway with Make

Run `make onvif_gateway` from the repository root. If `go2rtc.yaml` is missing, Make creates it from the [Docker template](../../docker/onvif-gateway.example.yaml). The template includes commented examples for streams, individual ONVIF devices and an FFmpeg-generated sub-stream.

On Windows, start Docker Desktop and double-click [`onvif-gateway.cmd`](../../onvif-gateway.cmd) in the repository root. The launcher creates `go2rtc.yaml` from the same template if needed and starts the gateway with Docker Compose.

1. Edit `go2rtc.yaml` to set your camera sources. Give each device under `onvif.devices` a unique HTTP `listen` port and one stream name in `channels`. A unique `serial_number` keeps the device identity stable when its address changes.
2. Publish each device's HTTP port in [Compose](../../docker/compose.onvif.yaml), using the same port number on the host and in the container. All devices share the RTSP port configured in `rtsp.listen`. Use `GO2RTC_BIND_ADDRESS` to publish the ports on an address accessible to the client.
3. Run `make onvif_gateway` or `onvif-gateway.cmd` again to apply the configuration. Add each device to m.sphere at the gateway address and its ONVIF port, for example `20001`. The service path is `/onvif/device_service`. Assign the imported channels to an area before opening Live View.

Each invocation builds `go2rtc-onvif:local` from the current source and recreates the gateway container, so go2rtc reads the updated YAML at startup. To choose another image tag and config file, run:

```bash
make onvif_gateway GO2RTC_IMAGE=registry.example.net/go2rtc:multiport GO2RTC_CONFIG=./go2rtc.yaml
```

To enable authentication, set `username` and `password` under `rtsp` in the local `go2rtc.yaml`. Make creates this file with owner-only permissions, and Git ignores it.

```yaml
rtsp:
  listen: ":8554"
  username: admin
  password: "admin"
```

Run `make onvif_gateway` and enter the configured credentials in the ONVIF client. Choose a separate password for production. If a deployment system supplies the password, set `password: "${GO2RTC_PASSWORD}"` and provide `GO2RTC_PASSWORD` in the environment when running Make.

Run `make onvif_gateway_stop` to stop the gateway and keep its container, image, and configuration for the next startup. If you started it with a custom `COMPOSE_PROJECT_NAME`, use the same name when stopping it.

Compose publishes the API and RTSP ports on loopback by default. To change either port, set the corresponding `listen` in `go2rtc.yaml` and pass the same port as `GO2RTC_API_PORT` or `GO2RTC_RTSP_PORT` when running Make. If a device HTTP port cannot be opened, go2rtc logs the error and closes the other listeners in that group.

With `use_global_identification: true` (the default), each device inherits global identification except for `name` and `serial_number`. The fallback name is the device key and the fallback serial number is the ONVIF host and port. Set `use_global_identification: false` to start from go2rtc's built-in identification defaults. The regular endpoint on `api.listen` continues to serve the global identification and all streams.

`GetSnapshotUri` returns a JPEG URL on the device's HTTP port. If the gateway has credentials, the client uses them for HTTP Basic authentication when downloading the JPEG. The snapshot URL accepts profiles of that device.

Use RTSP credentials to protect streams. ONVIF takes its SOAP credentials from `rtsp`, with `api` credentials as a fallback for SOAP only. Device ports scope the ONVIF catalog. The shared RTSP server uses the same credentials for all streams and skips authentication for loopback peers. Configure `api` credentials separately to protect the WebUI. Set `api.local_auth: true` to require them for local requests as well. Keep these listeners on a trusted network.

### Several profiles for one channel

Define the sources in `streams.<channel>.profiles` and reference the channel in `onvif.devices.<device>.channels`. The [Docker template](../../docker/onvif-gateway.example.yaml) includes a sub-stream generated from the main stream with FFmpeg. This example uses two RTSP sources from the camera.

```yaml
streams:
  entrance:
    profiles:
      main: rtsp://192.0.2.21/stream1
      sub: rtsp://192.0.2.21/stream2

onvif:
  devices:
    entrance:
      listen: ":20001"
      channels: [entrance]
```

`main` is required. Each profile accepts a source URL or a list of source URLs. With the default RTSP port, ONVIF advertises `rtsp://gateway:8554/entrance/main` and `rtsp://gateway:8554/entrance/sub`. A single stream without `profiles` uses its channel name as the RTSP path. The RTSP paths `/entrance` and `/entrance_sub` also work. Keep generated names such as `entrance_sub` unique across `streams`. If a profile path already belongs to a stream with that name, ONVIF uses the profile's generated stream name. In m.sphere, add the device using the gateway address and ONVIF port `20001`.

## Tested clients

Go2rtc works as ONVIF server:

- Happytime onvif client (windows)
- Home Assistant ONVIF integration (linux)
- Onvier (android)
- ONVIF Device Manager (windows)

PS. Supports only TCP transport for RTSP protocol. UDP and HTTP transports - unsupported yet.

## Tested cameras

Go2rtc works as ONVIF client:

- Dahua IPC-K42
- OpenIPC
- Reolink RLC-520A
- TP-Link Tapo TC60

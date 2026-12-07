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

Go2rtc has one video source and one profile per stream.

The ONVIF endpoints use ONVIF credentials. They take the `username` and `password` from the RTSP module, or from the API module when no RTSP username is set.

ONVIF clients receive a video stream from the RTSP module and snapshots from the API module. And they will use the same username and password that you provided to connect to ONVIF.

### Device identification

Set these optional fields in `go2rtc.yaml` to customize identification at `/onvif_device` and `/onvif/device_service`. Both default endpoints expose all go2rtc streams as profiles.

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

### Named devices

Use `onvif.routes` to expose selected streams as a separate ONVIF device. For example, add `http://go2rtc:1984/onvif/device_service/camera1` in ONVIF Device Manager with the following config. The same device is also available at `/onvif_device/camera1`.

```yaml
streams:
  entrance_main: rtsp://192.168.1.123/stream1
  entrance_sub: rtsp://192.168.1.123/stream2

onvif:
  manufacturer: HIKVISION
  onvif_version: "20.06"
  routes:
    camera1:
      name: Entrance
      model: iDS-2CD7A26G0/P-IZHS
      profiles: [entrance_main, entrance_sub]
```

Each route requires a list of distinct go2rtc stream names. Profiles appear in the listed order and are available while their streams are registered. Route names start with an ASCII letter or digit and can also contain underscores and hyphens.

The device name defaults to the route name, for example `camera1`. Set `name` on the route to customize the display name or set `name: ""` to omit the name from `GetScopes`.

The global `serial_number` applies to the default device. A named device uses its own `serial_number` when set. With an empty or omitted `serial_number`, its Device ID combines the request host and port with `/onvif_device/<name>`, for example `go2rtc:1984/onvif_device/camera1`. Both URLs return the same ID when the host and port match. This rule applies to both values of `use_global_identification`. Set an explicit `serial_number` for an ID that stays fixed across addresses. All routes report the gateway's network interface.

Routes inherit the remaining identification fields from `onvif` by default. Set `use_global_identification: false` on a route to use the built-in go2rtc defaults for the remaining fields omitted on that route.

If `api.allow_paths` is set, include `/onvif/` for the device and media service URLs. Include `/onvif_device` and `/onvif_device/` to enable the short URLs.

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

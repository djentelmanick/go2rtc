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

The ONVIF module does not support Basic authentication. Therefore `/onvif/*` will use the `username` and `password` from the RTSP module. If it is not specified, it will use `username` and `password` from the API module.

ONVIF clients receive a video stream from the RTSP module and snapshots from the API module. And they will use the same username and password that you provided to connect to ONVIF.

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

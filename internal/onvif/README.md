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

### Devices on separate ports

Use `onvif.devices` to expose several ONVIF devices from one go2rtc instance. Each device has its own HTTP port and advertises one video source and one profile. Video uses the shared `rtsp.listen` port.

1. Copy the [multiport YAML example](../../go2rtc-onvif-multiport.example.yaml) to `go2rtc.yaml` and replace the example sources in `streams`. Set `GO2RTC_PASSWORD` in the go2rtc process environment before starting the example.
2. Give each device a unique `listen` port, one stream name in `channels`, and its own `identification`. Set a unique `serial_number` to keep the device identity stable when its address changes.
3. Start go2rtc or use **Save & Restart** in the config editor. The listeners are opened at startup. If one device port cannot be opened, go2rtc logs the error and closes the other listeners in that group.
4. Add each device to the ONVIF client using the go2rtc host and the device's port. For the example on the same machine, use `http://127.0.0.1:20001/onvif/device_service` for Entrance and `http://127.0.0.1:20002/onvif/device_service` for Parking. In a form that takes address and port separately, choose ONVIF and enter `127.0.0.1` and the corresponding port. In m.sphere, assign the imported channels to an area before opening Live View.

For Docker, use a go2rtc image built with this feature and publish the device ports and the RTSP port. Keep the host and container port numbers the same so the advertised service and stream URLs work. For a client on the Docker host, publish on loopback:

```yaml
volumes:
  - ./go2rtc.yaml:/config/go2rtc.yaml
environment:
  GO2RTC_PASSWORD: "${GO2RTC_PASSWORD:?Set GO2RTC_PASSWORD}"
ports:
  - "127.0.0.1:1984:1984" # WebUI and the default ONVIF endpoint
  - "127.0.0.1:8554:8554" # Shared RTSP server
  - "127.0.0.1:20001:20001" # Entrance
  - "127.0.0.1:20002:20002" # Parking
```

After changing the published ports in Compose, recreate the container. To swap devices between two published ports, edit both `listen` values and restart go2rtc.

With `use_global_identification: true` (the default), each device inherits global identification except for `name` and `serial_number`. The fallback name is the device key and the fallback serial number is the ONVIF host and port. Set `use_global_identification: false` to start from go2rtc's built-in identification defaults. The regular endpoint on `api.listen` continues to serve the global identification and all streams.

Use RTSP credentials to protect streams. ONVIF takes its SOAP credentials from `rtsp`, with `api` credentials as a fallback for SOAP only. Device ports scope the ONVIF catalog. The shared RTSP server uses the same credentials for all streams and skips authentication for loopback peers. Configure `api` credentials separately to protect the WebUI. Set `api.local_auth: true` to require them for local requests as well. Keep these listeners on a trusted network.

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

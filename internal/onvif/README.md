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

### Devices on separate ports

Use `onvif.devices` to expose several ONVIF devices from one go2rtc instance. Each device has its own HTTP port and advertises one video source with all profiles of the selected channel. Video uses the shared `rtsp.listen` port.

`GetSnapshotUri` returns a JPEG URL on the device's HTTP port. If the gateway has credentials, the client uses those same credentials for HTTP Basic authentication when downloading the JPEG. Keep device ports on a trusted network or use TLS at the network edge. The snapshot URL accepts only profiles of that device.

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

#### Run the gateway with Make

Run `make onvif_gateway` from the repository root. On first startup, Make copies the [starter config](../../docker/onvif-gateway.example.yaml) to `go2rtc.yaml` if the file is absent. The starter config enables global ONVIF identification with sample camera settings. The example `streams` and `onvif.devices` entries are commented out. Edit `go2rtc.yaml` to configure the running gateway.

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

The [gateway Compose file](../../docker/compose.onvif.yaml) publishes ports `1984` and `8554` on loopback. Set `GO2RTC_BIND_ADDRESS` to an address accessible to your ONVIF client.

1. To add or change a device port, set `onvif.devices.<device>.listen` in `go2rtc.yaml` and publish that port under `ports` in `docker/compose.onvif.yaml`. Use the same port number on the host and in the container.
2. To change the API or RTSP port, set the corresponding `listen` in `go2rtc.yaml` and pass the same port through `GO2RTC_API_PORT` or `GO2RTC_RTSP_PORT` when running Make.
3. Run `make onvif_gateway` again after changing any listener or port mapping. This also applies when swapping devices between two ports that are already published.

With `use_global_identification: true` (the default), each device inherits global identification except for `name` and `serial_number`. The fallback name is the device key and the fallback serial number is the ONVIF host and port. Set `use_global_identification: false` to start from go2rtc's built-in identification defaults. The regular endpoint on `api.listen` continues to serve the global identification and all streams.

Use RTSP credentials to protect streams. ONVIF takes its SOAP credentials from `rtsp`, with `api` credentials as a fallback for SOAP only. Device ports scope the ONVIF catalog. The shared RTSP server uses the same credentials for all streams and skips authentication for loopback peers. Configure `api` credentials separately to protect the WebUI. Set `api.local_auth: true` to require them for local requests as well. Keep these listeners on a trusted network.

### Several profiles for one channel

Define the sources in `streams.<channel>.profiles` and reference the channel in `onvif.devices.<device>.channels`.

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

`main` is required. Each profile accepts a source URL or a list of source URLs. The main profile keeps the channel name. Each additional profile uses `<channel>_<profile>`. Keep those generated names unique across `streams`. With the default RTSP port, the example advertises `rtsp://gateway:8554/entrance` and `rtsp://gateway:8554/entrance_sub` for the two profiles of the same video source. In m.sphere, add the device once using the gateway address and port `20001`.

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

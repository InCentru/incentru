# Home Assistant builds this on the machine itself. It keeps an app's files in /data, which belongs
# to root: incentru makes the folder its own when it starts, then runs as an ordinary user.
FROM ghcr.io/incentru/incentru:latest
USER 0:0
ENV INCENTRU_STATE_DIR=/data INCENTRU_NAME="Home Assistant"
LABEL io.hass.type="app" io.hass.version="1" io.hass.arch="amd64|aarch64"

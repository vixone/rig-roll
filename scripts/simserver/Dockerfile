# A pretend rented server: Ubuntu or Debian with systemd and sshd, and nothing
# of rig-roll. sim.sh builds and starts it.
ARG BASE=ubuntu:24.04
FROM ${BASE}
RUN apt-get update \
 && apt-get install -y --no-install-recommends systemd systemd-sysv dbus openssh-server iproute2 ca-certificates \
 && systemctl enable ssh
# docker stop and restart shut systemd down as a reboot does.
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]

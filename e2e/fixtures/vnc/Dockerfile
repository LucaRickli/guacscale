FROM alpine:3.25
RUN apk add --no-cache tigervnc xsetroot
# A solid magenta root window, so the test can check one pixel.
CMD Xvnc :0 -geometry 800x600 -depth 24 -SecurityTypes None -AlwaysShared -rfbport 5900 & \
    for i in $(seq 50); do DISPLAY=:0 xsetroot -solid '#ff00ff' 2>/dev/null && break; sleep 0.1; done; \
    wait

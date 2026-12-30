# A small app, to test that credrun gives secrets to images that people build themselves.
FROM alpine:3.20
# This secret is for one step of the build. Only its length stays in the image.
RUN --mount=type=secret,id=token wc -c < /run/secrets/token > /token-length
USER nobody
CMD ["sh", "-c", "echo \"$APP_MODE $(id -un) $(cat /token-length) $(cat /run/secrets/password)\""]

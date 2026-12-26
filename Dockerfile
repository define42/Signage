FROM nginx:stable-alpine

ARG SIGNAGE_RELEASE_URL=""
COPY web/fetch-release.sh /usr/local/bin/fetch-release.sh
RUN sh /usr/local/bin/fetch-release.sh /srv/boot

COPY web/nginx.conf /etc/nginx/nginx.conf
COPY examples/screen/ /usr/share/nginx/html/screen/
RUN rm -f /usr/share/nginx/html/*.html \
    && chmod 0644 /etc/nginx/nginx.conf \
    && chmod -R a+rX /usr/share/nginx/html/screen

USER nginx
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -Y off -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["nginx"]
CMD ["-g", "daemon off;"]

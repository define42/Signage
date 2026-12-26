FROM nginx:stable-alpine

COPY web/nginx.conf /etc/nginx/nginx.conf
COPY examples/screen/ /usr/share/nginx/html/screen/
RUN rm -f /usr/share/nginx/html/*.html \
    && mkdir -p /srv/boot \
    && chmod 0644 /etc/nginx/nginx.conf \
    && chmod -R a+rX /usr/share/nginx/html/screen

USER nginx
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -Y off -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["nginx"]
CMD ["-g", "daemon off;"]

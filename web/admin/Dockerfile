FROM node:24-alpine AS build

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

FROM nginx:1.27-alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html

# Run nginx as the unprivileged nginx user. The file capability lets it bind port 80,
# and the pid file lives in /tmp because /run is not writable by that user.
RUN apk add --no-cache libcap \
    && setcap cap_net_bind_service=+ep /usr/sbin/nginx \
    && sed -i 's|^pid .*|pid /tmp/nginx.pid;|' /etc/nginx/nginx.conf \
    && chown -R nginx:nginx /var/cache/nginx /var/log/nginx /etc/nginx/conf.d /usr/share/nginx/html \
    && apk del libcap

USER nginx

EXPOSE 80

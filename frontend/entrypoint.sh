#!/bin/sh

# Replace placeholders with actual environment variables. Sign-in is configured
# on the API; the frontend reads it from GET /auth/config.
sed -i "s|__BACKEND_URL__|${BACKEND_URL}|g" /usr/share/nginx/html/config.js

# Start nginx
exec nginx -g 'daemon off;'

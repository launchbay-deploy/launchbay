# Build stage
# The same major version CI tests with.
FROM node:22-alpine AS builder

WORKDIR /app

# Copy package files
COPY package*.json ./

# Install dependencies
RUN npm ci

# Copy source files
COPY . .

# The version the About dialog reports for the frontend. Unset, it says "dev".
ARG VERSION=
ENV VITE_APP_VERSION=${VERSION}

# Build the application
# npm run build, not vite build: the former runs tsc first, so a type error
# fails the image rather than shipping.
RUN npm run build

# Production stage
FROM nginx:alpine

# Copy built assets from builder stage
COPY --from=builder /app/dist /usr/share/nginx/html

# Copy nginx configuration
COPY nginx.conf /etc/nginx/conf.d/default.conf

# Copy entrypoint script
COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

# Expose port 80
EXPOSE 80

# Start nginx via entrypoint script
ENTRYPOINT ["/entrypoint.sh"]

#!/bin/bash
set -e # Berhenti otomatis jika ada command yang gagal/error

PEM_PATH=$1
SERVER_IP="13.212.117.42"
SERVER_USER="ubuntu"

# The image the app runs. Must be the name .docker/docker-compose.prod.yml
# uses, otherwise the freshly built image is loaded but never started.
APP_IMAGE="${APP_IMAGE:-dockerpipigendut/dating-backend:latest}"

if [ -z "$PEM_PATH" ]; then
    echo "Error: Please provide the path to your .pem file."
    echo "Usage: ./scripts/deploy_prod.sh /path/to/your/key.pem"
    exit 1
fi

echo "--- 🚀 Preparing Deployment to $SERVER_IP ---"

# 0. Stop early if the production env file would keep the app from starting
bash ./scripts/check_prod_env.sh .env.production

# 1. Build Local Docker Image
echo "📦 Menarik semua library (vendoring) secara lokal di Macbook Anda (Native ARM) agar tidak nge-crash..."
go mod vendor

echo "🔨 Mem-build Docker Image di komputer lokal (linux/amd64) menggunakan .docker/Dockerfile.prod..."
docker buildx build \
  --platform linux/amd64 \
  -f .docker/Dockerfile.prod \
  -t "$APP_IMAGE" \
  --load \
  .

echo "📦 Menyimpan Docker Image ke file .tar (bisa memakan waktu beberapa saat)..."
docker save "$APP_IMAGE" -o dating_backend_prod.tar

# Pastikan file tar benar-benar ada sebelum upload
if [ ! -f "dating_backend_prod.tar" ]; then
    echo "❌ Error: File dating_backend_prod.tar gagal dibuat. Proses dibatalkan."
    exit 1
fi

# 2. Sync files to server
echo "📦 Syncing files and Docker image to server..."
rsync -avz -e "ssh -i $PEM_PATH -o StrictHostKeyChecking=no" \
    --exclude '.git' \
    --exclude 'node_modules' \
    --exclude 'main' \
    --exclude 'backend.log' \
    --exclude '/lib/face-verification/models/*.onnx' \
    --exclude '/lib/face-verification/onnxruntime/*' \
    ./ $SERVER_USER@$SERVER_IP:~/app/

# 3. Setup Server & Run Docker
echo "🛠 Checking Docker on server and Loading Image..."
# The remote script is quoted ('EOF'), so pass the image name in explicitly.
ssh -i $PEM_PATH $SERVER_USER@$SERVER_IP "APP_IMAGE='$APP_IMAGE' bash -s" << 'EOF'
    set -e
    # Install Docker if not exists
    if ! [ -x "$(command -v docker)" ]; then
        echo "Installing Docker..."
        sudo apt-get update
        sudo apt-get install -y docker.io
    fi

    # Install Docker Compose V2 Plugin if missing
    if ! docker compose version > /dev/null 2>&1; then
        echo "Installing Docker Compose V2 from GitHub..."
        DOCKER_CONFIG=${DOCKER_CONFIG:-/usr/local/lib/docker}
        sudo mkdir -p $DOCKER_CONFIG/cli-plugins
        sudo curl -SL https://github.com/docker/compose/releases/download/v2.29.1/docker-compose-linux-x86_64 -o $DOCKER_CONFIG/cli-plugins/docker-compose
        sudo chmod +x $DOCKER_CONFIG/cli-plugins/docker-compose
    fi

    cd ~/app

    # FIX: jangan pakai $USER (ini penyebab error)
    sudo usermod -aG docker ubuntu || true

    # 3. Setup Nginx Bootstrap (for SSL challenge)
    if [ ! -f ".nginx/nginx.conf" ]; then
        echo "🌐 Setting up Nginx bootstrap for SSL..."
        cp .nginx/nginx.bootstrap.conf .nginx/nginx.conf
    fi

    echo "📦 Me-load Docker image di server..."
    sudo docker load -i dating_backend_prod.tar
    # Stop here rather than start an old image if the load did not produce the tag compose runs.
    sudo docker image inspect "$APP_IMAGE" > /dev/null

    echo "🛑 Menghentikan service Nginx atau Apache di host yang mungkin menggunakan port 80/443..."
    sudo systemctl stop nginx 2>/dev/null || true
    sudo systemctl disable nginx 2>/dev/null || true
    sudo systemctl stop apache2 2>/dev/null || true
    sudo systemctl disable apache2 2>/dev/null || true

    echo "🚀 Starting services..."

    echo "📥 Mendownload model ONNX dan file Lib (.so) langsung di server Host (menghemat docker image)..."
    bash ./scripts/setup_ml.sh

    # Gunakan V2: "docker compose" bukan "docker-compose"
    # --env-file fills the ${DB_*} placeholders in the compose file
    # sudo drops the environment, so APP_IMAGE is passed through explicitly.
    sudo APP_IMAGE="$APP_IMAGE" docker compose --env-file .env.production -f .docker/docker-compose.prod.yml up -d

    # Confirm the running container is the image that was just loaded.
    running="$(sudo docker inspect --format '{{.Image}}' dating_backend_prod)"
    loaded="$(sudo docker image inspect --format '{{.Id}}' "$APP_IMAGE")"
    if [ "$running" != "$loaded" ]; then
        echo "❌ dating_backend_prod is not running the image that was just deployed ($APP_IMAGE)."
        exit 1
    fi
    echo "✅ dating_backend_prod is running $APP_IMAGE ($loaded)"
EOF

echo "🧹 Membersihkan file .tar lokal dan server..."
ssh -i $PEM_PATH $SERVER_USER@$SERVER_IP "rm -f ~/app/dating_backend_prod.tar"
rm -f dating_backend_prod.tar

echo "--- ✅ Deployment Sync Finished ---"
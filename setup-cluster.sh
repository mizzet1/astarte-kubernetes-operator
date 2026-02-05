#!/bin/bash
set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Configuration
MINIKUBE_IP="192.168.49.200"
METALLB_START="192.168.49.200"
METALLB_END="192.168.49.250"
HAPROXY_IP="192.168.49.210"
SCYLLA_IP="192.168.49.100"
RABBIT_IP="192.168.49.110"
REALM_NAME="myrealm"
WORK_DIR="/tmp/astarte-minikube"

echo -e "${GREEN}=== Astarte Local K8S Cluster Setup ===${NC}"

# Step 1: Create local Kubernetes cluster
echo -e "${YELLOW}[1/8] Setting up Minikube cluster...${NC}"
minikube delete 2>/dev/null || true
minikube start --cpus=4 --memory=8192 --disk-size=20g --driver=docker --static-ip ${MINIKUBE_IP}

# Step 2: Configure MetalLB
echo -e "${YELLOW}[2/8] Configuring MetalLB...${NC}"
minikube addons enable metallb
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  namespace: metallb-system
  name: config
data:
  config: |
    address-pools:
    - name: default
      protocol: layer2
      addresses:
      - ${METALLB_START}-${METALLB_END}
EOF

# Step 3: Install cert-manager
echo -e "${YELLOW}[3/8] Installing cert-manager...${NC}"
kubectl create namespace cert-manager
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.14.7/cert-manager.yaml
kubectl create namespace astarte

# Wait for cert-manager to be ready
echo "Waiting for cert-manager to be ready..."
kubectl wait --for=condition=available --timeout=300s deployment/cert-manager -n cert-manager
kubectl wait --for=condition=available --timeout=300s deployment/cert-manager-webhook -n cert-manager

# Step 4: Install HAProxy
echo -e "${YELLOW}[4/8] Installing HAProxy Ingress Controller...${NC}"
helm repo add haproxytech https://haproxytech.github.io/helm-charts
helm repo update
helm upgrade haproxy-kubernetes-ingress haproxytech/kubernetes-ingress \
  --create-namespace \
  --install \
  --namespace haproxy-controller \
  --set controller.service.loadBalancerIP=${HAPROXY_IP} \
  --set controller.service.externalTrafficPolicy=Local \
  --set controller.service.type=LoadBalancer \
  --set controller.service.enablePorts.quic=false

# Step 5: Build and install Astarte Operator
echo -e "${YELLOW}[5/8] Building and installing Astarte Operator...${NC}"
eval $(minikube docker-env)
docker build -t astarte-operator-local:dev .
helm upgrade my-astarte-operator ./charts/astarte-operator \
  --set image.repository=astarte-operator-local \
  --set image.tag=dev \
  --set image.pullPolicy=IfNotPresent \
  --install

# Revert Docker environment
unset DOCKER_TLS_VERIFY
unset DOCKER_HOST
unset DOCKER_CERT_PATH
unset MINIKUBE_ACTIVE_DOCKERD

# Step 6: Run external ScyllaDB and RabbitMQ
echo -e "${YELLOW}[6/8] Setting up external ScyllaDB and RabbitMQ...${NC}"
docker container ls --all | grep scylladb/scylla | awk '{print $1}' | xargs docker rm -f 2>/dev/null || true
docker container ls --all | grep rabbitmq:3 | awk '{print $1}' | xargs docker rm -f 2>/dev/null || true

docker run --name temp-scylla --network minikube --ip ${SCYLLA_IP} --hostname temp-scylla -d scylladb/scylla --smp 1 --authenticator PasswordAuthenticator
docker run -d --network minikube --ip ${RABBIT_IP} --hostname my-rabbit --name my-rabbit -e RABBITMQ_DEFAULT_USER=guest -e RABBITMQ_DEFAULT_PASS=guest -e RABBITMQ_DEFAULT_VHOST=/ -p 15672:15672 rabbitmq:3-management

# Create secrets
kubectl create secret generic scylladb-connection-secret --namespace astarte --from-literal=username=cassandra --from-literal=password=cassandra --dry-run=client -o yaml | kubectl apply -f -
kubectl create secret generic rabbitmq-connection-secret --namespace astarte --from-literal=username=guest --from-literal=password=guest --dry-run=client -o yaml | kubectl apply -f -

# Step 7: Generate TLS certificate
echo -e "${YELLOW}[7/8] Generating TLS certificate...${NC}"
mkdir -p ${WORK_DIR}
cd ${WORK_DIR}
openssl req -x509 -newkey rsa:4096 -days 365 -sha256 -nodes \
  -keyout privkey.pem \
  -out cert.pem \
  -subj '/CN=*.sslip.io'
kubectl create secret tls astarte-tls-cert -n astarte --cert=cert.pem --key=privkey.pem --dry-run=client -o yaml | kubectl apply -f -

# Wait for ScyllaDB to be ready
echo "Waiting for ScyllaDB to be ready..."
sleep 30

# Step 8: Deploy Astarte
echo -e "${YELLOW}[8/8] Deploying Astarte...${NC}"
kubectl apply -f - <<EOF
apiVersion: api.astarte-platform.org/v2alpha1
kind: Astarte
metadata:
  name: astarte
  namespace: astarte
spec:
  version: 1.3.0
  api:
    host: api.astarte.${HAPROXY_IP}.sslip.io
    ssl: true
  cassandra:
    connection:
      nodes:
        - host: "${SCYLLA_IP}"
          port: 9042
      credentialsSecret:
        name: scylladb-connection-secret
        usernameKey: username
        passwordKey: password
  vernemq:
    deploy: true
    replicas: 1
    host: broker.astarte.${MINIKUBE_IP}.sslip.io
    port: 1883
    sslListener: true
    sslListenerCertSecretName: astarte-tls-cert
    image: "docker.io/astarte/vernemq:1.3-snapshot"
  rabbitmq:
    connection:
      host: ${RABBIT_IP}
      port: 5672
      credentialsSecret:
        name: rabbitmq-connection-secret
        usernameKey: username
        passwordKey: password
  components:
    realmManagement:
      image: "docker.io/astarte/astarte_realm_management:1.3-snapshot"
    dataUpdaterPlant:
      image: "docker.io/astarte/astarte_data_updater_plant:1.3-snapshot"
    appengineApi:
      image: "docker.io/astarte/astarte_appengine_api:1.3-snapshot"
    pairing:
      image: "docker.io/astarte/astarte_pairing:1.3-snapshot"
    triggerEngine:
      image: "docker.io/astarte/astarte_trigger_engine:1.3-snapshot"
    housekeeping:
      image: "docker.io/astarte/astarte_housekeeping:1.3-snapshot"
    dashboard:
      image: "docker.io/astarte/astarte-dashboard:1.2.1-rc.0"
      deploy: true
EOF

# Configure AstarteDefaultIngress
echo "Configuring AstarteDefaultIngress..."
kubectl apply -f - <<EOF
apiVersion: ingress.astarte-platform.org/v2alpha1
kind: AstarteDefaultIngress
metadata:
  annotations:
    ingress.astarte-platform.org/ingress-controller-selector: haproxy.org
  name: adi
  namespace: astarte
spec:
  api:
    cors: true
    deploy: true
    exposeHousekeeping: true
    tlsSecret: astarte-tls-cert
  astarte: astarte
  broker:
    deploy: true
    serviceType: LoadBalancer
  dashboard:
    deploy: true
    host: dashboard.astarte.${HAPROXY_IP}.sslip.io
    ssl: true
    tlsSecret: astarte-tls-cert
  ingressClass: haproxy
EOF

echo -e "${GREEN}Waiting for Astarte pods to be ready...${NC}"
sleep 10
kubectl wait --for=condition=ready pod -l app=astarte -n astarte --timeout=600s || true

# Create Realm
echo -e "${GREEN}Creating realm '${REALM_NAME}'...${NC}"
kubectl get secret -n astarte astarte-housekeeping-public-key -o json | jq -r '.data["public-key"]' | base64 -d > astarte-housekeeping-public.key
kubectl get secret -n astarte astarte-housekeeping-private-key -o=jsonpath={.data.private-key} | base64 -d > housekeeping_private.pem

astartectl utils gen-keypair ${REALM_NAME}

astartectl housekeeping realms create ${REALM_NAME} \
  --astarte-url https://api.astarte.${HAPROXY_IP}.sslip.io \
  --realm-public-key ${REALM_NAME}_public.pem \
  -k housekeeping_private.pem \
  --ignore-ssl-errors -y

astartectl utils gen-jwt all-realm-apis -k ${REALM_NAME}_private.pem -e 0 > ${REALM_NAME}_jwt.txt

# Install Interfaces
echo -e "${GREEN}Installing standard interfaces...${NC}"
curl -L -o org.astarte-platform.genericcommands.ServerCommands.json "https://raw.githubusercontent.com/astarte-platform/astarte/refs/heads/master/standard-interfaces/org.astarte-platform.genericcommands.ServerCommands.json"
curl -L -o org.astarte-platform.genericevents.DeviceEvents.json "https://raw.githubusercontent.com/astarte-platform/astarte/refs/heads/master/standard-interfaces/org.astarte-platform.genericevents.DeviceEvents.json"
curl -L -o org.astarte-platform.genericsensors.AvailableSensors.json "https://raw.githubusercontent.com/astarte-platform/astarte/refs/heads/master/standard-interfaces/org.astarte-platform.genericsensors.AvailableSensors.json"
curl -L -o org.astarte-platform.genericsensors.SamplingRate.json "https://raw.githubusercontent.com/astarte-platform/astarte/refs/heads/master/standard-interfaces/org.astarte-platform.genericsensors.SamplingRate.json"
curl -L -o org.astarte-platform.genericsensors.Values.json "https://raw.githubusercontent.com/astarte-platform/astarte/refs/heads/master/standard-interfaces/org.astarte-platform.genericsensors.Values.json"

astartectl realm-management interfaces \
  sync org.astarte-platform.genericcommands.ServerCommands.json \
  org.astarte-platform.genericevents.DeviceEvents.json \
  org.astarte-platform.genericsensors.AvailableSensors.json \
  org.astarte-platform.genericsensors.SamplingRate.json \
  org.astarte-platform.genericsensors.Values.json \
  --astarte-url https://api.astarte.${HAPROXY_IP}.sslip.io \
  -r ${REALM_NAME} -k ${REALM_NAME}_private.pem --ignore-ssl-errors -y

echo -e "${GREEN}=== Setup Complete! ===${NC}"
echo -e "${GREEN}Realm JWT token:${NC}"
cat ${REALM_NAME}_jwt.txt
echo ""
echo -e "${GREEN}URLs:${NC}"
echo -e "  API: https://api.astarte.${HAPROXY_IP}.sslip.io"
echo -e "  Dashboard: https://dashboard.astarte.${HAPROXY_IP}.sslip.io"
echo -e "  Broker: broker.astarte.${MINIKUBE_IP}.sslip.io"
echo ""
echo -e "${GREEN}Working directory: ${WORK_DIR}${NC}"
echo -e "  - Realm keys: ${REALM_NAME}_private.pem, ${REALM_NAME}_public.pem"
echo -e "  - JWT token: ${REALM_NAME}_jwt.txt"
echo -e "  - Housekeeping key: housekeeping_private.pem"
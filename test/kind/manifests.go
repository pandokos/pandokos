//go:build kind

package kind

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// postgresManifest is the Deployment and Service of the test database: TLS on, data in memory (an emptyDir
// of the node's memory), the superuser's password from a Secret.
func postgresManifest(image string) string {
	return fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata: {name: postgres}
spec:
  replicas: 1
  selector: {matchLabels: {app: postgres}}
  template:
    metadata: {labels: {app: postgres}}
    spec:
      securityContext: {fsGroup: 70}
      containers:
        - name: postgres
          image: %s
          args: [-c, ssl=on, -c, ssl_cert_file=/tls/tls.crt, -c, ssl_key_file=/tls/tls.key, -c, max_connections=200]
          env:
            - {name: POSTGRES_DB, value: pandokos}
            - {name: PGDATA, value: /var/lib/postgresql/data/pgdata}
            - name: POSTGRES_PASSWORD
              valueFrom: {secretKeyRef: {name: pg-superuser, key: password}}
          ports: [{containerPort: 5432}]
          readinessProbe:
            # TCP, not the socket: the entrypoint's temporary server for initdb listens on the socket only and then stops.
            exec: {command: [pg_isready, -h, 127.0.0.1, -U, postgres, -d, pandokos]}
            periodSeconds: 2
          volumeMounts:
            - {name: tls, mountPath: /tls, readOnly: true}
            - {name: data, mountPath: /var/lib/postgresql/data}
      volumes:
        - name: tls
          secret: {secretName: pg-tls, defaultMode: 0440}
        - name: data
          emptyDir: {medium: Memory}
---
apiVersion: v1
kind: Service
metadata: {name: postgres}
spec:
  selector: {app: postgres}
  ports: [{port: 5432, targetPort: 5432}]
`, image)
}

// valkeyManifest is the Deployment and Service of the test Valkey: TLS only, the ACL of the Secret, no
// persistence.
func valkeyManifest(image string) string {
	return fmt.Sprintf(`apiVersion: apps/v1
kind: Deployment
metadata: {name: valkey}
spec:
  replicas: 1
  selector: {matchLabels: {app: valkey}}
  template:
    metadata: {labels: {app: valkey}}
    spec:
      securityContext: {fsGroup: 999}
      containers:
        - name: valkey
          image: %s
          command:
            - valkey-server
            - --tls-port
            - "6379"
            - --port
            - "0"
            - --tls-cert-file
            - /tls/server.pem
            - --tls-key-file
            - /tls/server.key
            - --tls-ca-cert-file
            - /tls/ca.pem
            - --tls-auth-clients
            - "no"
            - --aclfile
            - /acl/users.acl
            - --save
            - ""
            - --appendonly
            - "no"
            - --maxmemory-policy
            - noeviction
          ports: [{containerPort: 6379}]
          readinessProbe:
            tcpSocket: {port: 6379}
            periodSeconds: 2
          volumeMounts:
            - {name: tls, mountPath: /tls, readOnly: true}
            - {name: acl, mountPath: /acl, readOnly: true}
      volumes:
        - name: tls
          secret: {secretName: valkey-tls, defaultMode: 0440}
        - name: acl
          secret: {secretName: valkey-acl, defaultMode: 0440}
---
apiVersion: v1
kind: Service
metadata: {name: valkey}
spec:
  selector: {app: valkey}
  ports: [{port: 6379, targetPort: 6379}]
`, image)
}

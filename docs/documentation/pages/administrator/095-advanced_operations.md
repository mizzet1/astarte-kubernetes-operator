# Advanced operations

This section provides guidance on some delicate operations that must be performed manually as they
could potentially result in data loss or other types of irrecoverable damage.

*Always be careful while performing these operations!*

Advanced operations are described in the following sections:
- [Advanced operations](#advanced-operations)
  - [Backup your Astarte resources](#backup-your-astarte-resources)
  - [Restore your backed up Astarte instance](#restore-your-backed-up-astarte-instance)
  - [Set up an instance id](#set-up-an-instance-id)
  - [Assign an `astarteInstanceID` to an existing Astarte instance](#assign-an-astarteinstanceid-to-an-existing-astarte-instance)

---

## Backup your Astarte resources

Backing up your Astarte resources is crucial in all those cases when your Astarte instance has to be
restored after an unforeseen event (e.g. accidental deletion of resources, deletion of the
Operator - as it will be discussed later on - etc.).

A full recovery of your Astarte instance along with all the persisted data is possible **if and only
if** your Cassandra/Scylla instance is deployed independently from Astarte, i.e. it must be deployed
outside of the Astarte CR scope. Provided that this condition is met, all the data persist in the database even when Astarte is deleted from your cluster (for example when using an external ScyllaDB service).

To restore your Astarte instance all you have to do is saving the following resources:
+ Astarte CR;
+ AstarteDefaultIngress CR (if deployed);
+ CA certificate and key;
+ Housekeeping private and public keys;

When reconnecting to an external Cassandra/ScyllaDB that already holds your data, be sure to preserve the same `AstarteInstanceID` configuration used before the deletion. Changing the instance ID would make Astarte look for different keyspaces, preventing a smooth restoration. Assuming that the name of your Astarte is `astarte` and that it is deployed within the `astarte` namespace, it can be done simply executing the following commands:
```bash
kubectl get astarte -n astarte -o yaml > astarte-backup.yaml
kubectl get adi -n astarte -o yaml > adi-backup.yaml
kubectl get secret astarte-devices-ca -n astarte -o yaml > astarte-devices-ca-backup.yaml
kubectl get secret astarte-housekeeping-public-key -n astarte -o yaml > astarte-housekeeping-public-key-backup.yaml
kubectl get secret astarte-housekeeping-private-key -n astarte -o yaml > astarte-housekeeping-private-key-backup.yaml
```

> The operator checks for the public key secret `<astarte-name>-housekeeping-public-key`. If it
> exists, both keys are preserved and nothing is regenerated. If only the private key exists, the
> operator deletes it and generates a new key pair. Always back up both housekeeping secrets to keep
> existing keys.

---

## Restore your backed up Astarte instance

To restore your Astarte instance simply apply the resources you saved as described
[here](#backup-your-astarte-resources). Please, be aware that the order of the operations matters.

```bash
kubectl apply -f astarte-devices-ca-backup.yaml
kubectl apply -f astarte-housekeeping-public-key-backup.yaml
kubectl apply -f astarte-housekeeping-private-key-backup.yaml
kubectl apply -f astarte-backup.yaml
```

And when your Astarte resource is ready, to restore your AstarteDefaultIngress resource:

```bash
kubectl apply -f adi-backup.yaml
```

At the end of this step, your cluster is restored. Please, notice that the external IP of the
ingress services might have changed. Take action to ensure that the changes of the IP are reflected
anywhere appropriate in your deployment.

## Set up an instance id

`AstarteInstanceID` is the unique identifier associated with an Astarte instance.  
This parameter is optional and defaults to an empty string (`""`) for backward
compatibility with existing installations.  

When set, `AstarteInstanceID` allows multiple Astarte instances to share the same
database infrastructure by isolating their keyspaces. The identifier is used as a
prefix in Cassandra keyspace names.
The Operator validates AstarteInstanceID against the following regular expression:
`^[a-z]?[a-z0-9]{0,47}$` (must start with a lowercase letter, followed by up to 
47 lowercase letters or digits). If the value does not match this pattern, the 
validation webhook will reject the resource and Astarte will not start.

To enable this feature in a Kubernetes environment, the value must be provided in
the Astarte resource specification (`Spec.AstarteInstanceID`). At runtime, the
value is propagated through the environment variables:

- `ASTARTE_INSTANCE_ID`
- `DOCKER_VERNEMQ_ASTARTE_VMQ_PLUGIN__ASTARTE_INSTANCE_ID`

Note that once an `AstarteInstanceID` is configured, it cannot be changed.

## Assign an `astarteInstanceID` to an existing Astarte instance
Starting from Astarte Operator v24.5 and Astarte 1.2.x, it is possible to assign an `astarteInstanceID` trough the field `spec.astarteInstanceID` in the Astarte CR. This ID is used to uniquely identify an Astarte instance, especially in scenarios where multiple instances are deployed within the same Kubernetes cluster and share the same backend services (e.g., Cassandra/Scylla, RabbitMQ).

- It is mandatory to assign an `astarteInstanceID` when the same Scylla instance is used by multiple Astarte deployments.
- The `astarteInstanceID` must be unique across all Astarte instances sharing the same backend services.

> [!CAUTION]
> The procedure described in this section involves downtime for your Astarte instance and should only be performed if your Scylla instance is shared among multiple Astarte deployments.

Steps to assign an `astarteInstanceID` to an existing Astarte deployment:

**Step 1**

Choose a unique `astarteInstanceID` for your Astarte instance. This can be any string that uniquely identifies your instance. Since each Astarte Realm is associated with a Scylla keyspace, you will need to define a new keyspace name for each realm using this `astarteInstanceID`.

- The keyspace names must follow the pattern: `<astarteInstanceID><realm_name>`.
- Dashes (`-`) and underscores (`_`) characters are not allowed.
- The maximum length for keyspace names is 48 characters.
- Ensure that there are no keyspace name collisions with existing keyspaces in your Scylla instance.

**Step 2**

Backup your Astarte resources as described in the [Backup your Astarte resources](#backup-your-astarte-resources) section. This includes backing up the Astarte CR, devices CA secrets and Housekeeping keys.

**Step 3**

Delete your existing Astarte CR from the cluster. The Astarte instance will be deleted from the cluster.

**Step 4**

For each realm associated with your Astarte instance, handle the corresponding Scylla keyspaces to include the new `astarteInstanceID` prefix. Scylla does not support renaming keyspaces, so, for each Realm, you will need to:
- Create a new keyspace with the new name following the pattern `<astarteInstanceID><realm_name>` and the same replication settings as the old keyspace.
- Migrate the data from the old keyspace to the new keyspace.
- Drop the old keyspace once the data migration is complete.

**Step 5**

Edit the Astarte CR to include the `astarteInstanceID` field under the `spec` section with the value you chose in step 1.

**Step 6**

Restore the devices CA and Housekeeping keys by re-importing the secrets backed up in step 2 by following the instructions in the [Restore your backed up Astarte instance](#restore-your-backed-up-astarte-instance) section. Then, reapply the modified Astarte CR to the cluster. This will redeploy the Astarte instance with the assigned `astarteInstanceID`.

Always reuse the same `AstarteInstanceID` when reinstalling or upgrading the Operator to keep using the existing keyspaces and avoid data loss.

## Rotate the devices CA

Starting from Astarte 1.5, the CA which issues device certificates can be replaced without disconnecting devices. To do so, both the old and the new CA must be trusted for as long as devices use certificates issued by the old one.

The CAs trusted for device certificates are set with `spec.cfssl.caBundleSecret`, which references a Secret holding a PEM bundle in its `ca.crt` key. The bundle is used by both Pairing and VerneMQ. When it changes, VerneMQ loads it without restarting and keeps the open connections, while Pairing is restarted with a rolling update, unless you configured a different deployment strategy.

Keep in mind that:

- The bundle replaces the CA returned by CFSSL, so it must always include the CA which is currently issuing certificates. The Operator does not check this.
- The bundle must hold only certificates, and at least one of them must be a self-signed root CA. The Operator checks this when the Astarte resource is created or updated, but not when you change only the Secret: with an invalid bundle, running VerneMQ Pods keep using the last valid one, but restarted VerneMQ and Pairing Pods fail to start.
- VerneMQ uses the bundle only when `spec.vernemq.sslListener` is `true`. If TLS is terminated before VerneMQ, configure the same CAs there.
- Setting `caBundleSecret` for the first time, or removing it, restarts VerneMQ.

The following steps assume that your Astarte is named `astarte`, that it is deployed in the `astarte` namespace, and that the current CA is in the `astarte-devices-ca` Secret, which is the default. If you set `spec.cfssl.caSecret`, use that Secret instead.

**Step 1**

[Backup your Astarte resources](#backup-your-astarte-resources), then get the certificate of the current CA:

```bash
kubectl get secret astarte-devices-ca -n astarte -o jsonpath='{.data.tls\.crt}' | base64 -d > old-ca.crt
```

**Step 2**

Create a bundle with both the current CA and the new one, whose certificate and key are assumed to be in `new-ca.crt` and `new-ca.key`:

```bash
(cat old-ca.crt; echo; cat new-ca.crt) > ca-bundle.crt
kubectl create secret generic astarte-trusted-cas -n astarte --from-file=ca.crt=ca-bundle.crt
```

Then, reference it in the Astarte resource:

```yaml
spec:
  cfssl:
    caBundleSecret:
      name: astarte-trusted-cas
```

If you already use a bundle, add the new CA to its Secret instead.

**Step 3**

Wait until Pairing and **all** the VerneMQ Pods use the new bundle:

```bash
kubectl rollout status deployment/astarte-pairing -n astarte
```

If you have just set `caBundleSecret`, VerneMQ is restarted, so wait for its rollout too:

```bash
kubectl rollout status statefulset/astarte-vernemq -n astarte
```

If you changed an existing bundle, VerneMQ is not restarted. Check instead that each of its Pods has logged `Loaded 2 CA certificates`, which can take a couple of minutes:

```bash
kubectl logs astarte-vernemq-0 -n astarte | grep "CA certificates"
```

Do not go on before this step is complete: devices with a certificate issued by the new CA would be rejected.

**Step 4**

Create a **new** Secret with the new CA, and let CFSSL use it to issue certificates:

```bash
kubectl create secret tls astarte-devices-ca-new -n astarte --cert=new-ca.crt --key=new-ca.key
```

```yaml
spec:
  cfssl:
    caSecret:
      name: astarte-devices-ca-new
```

Do not change the content of the existing Secret instead, since CFSSL would not be restarted and would keep using the old CA.

**Step 5**

Wait until no device uses a certificate issued by the old CA. This takes at most the lifetime of device certificates, which is set by `spec.cfssl.certificateExpiry` and is 2190 hours (about 3 months) by default.

**Step 6**

Remove the old CA from the bundle:

```bash
kubectl create secret generic astarte-trusted-cas -n astarte --from-file=ca.crt=new-ca.crt \
  --dry-run=client -o yaml | kubectl apply -f -
```

From now on, devices which still have a certificate issued by the old CA can't connect until they request a new one. Devices which are already connected are not disconnected.

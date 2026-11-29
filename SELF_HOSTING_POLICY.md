# Self-hosting policy

Every feature in this repository works when you host it yourself. There is no licence key, no cloud-only flag and no
proprietary directory. Only billing and tenant-provisioning code may read the deployment mode (PRD PP-01, PP-02).

A self-hosted install makes no outbound network call that you did not configure: no telemetry, no update checks, no
phone-home. If usage reporting is ever added it will be off unless an admin turns it on (PRD GL-13, PP-27).

Your data, and your visitors' data, is never used to train or fine-tune any model, on our cloud or on yours (PRD PP-14).

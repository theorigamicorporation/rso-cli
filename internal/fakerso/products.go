package fakerso

// with is a copy of an answer with some fields replaced.
func with(base, changes map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(changes))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range changes {
		out[key] = value
	}
	return out
}

// products registers API keys and limits of models, quota changes, bucket
// settings and access, revisions of apps, workers, caches, alerts, connection
// poolers and the marketplace.
func (s *Server) products() {
	const created = "2026-01-02T03:04:05Z"

	shop := map[string]any{"id": "key-shop", "name": "shop", "preview": "rso-ai-shop", "models": []string{"small-model:latest"}, "createdBy": "ada", "createdAt": created,
		"expiresAt": "2099-01-02T03:04:05Z", "lastUsedAt": created, "monthlyTokenLimit": 1000000, "tokensThisMonth": 250000}
	free := with(shop, map[string]any{"id": "key-free", "name": "free", "preview": "rso-ai-free", "models": []string{}, "expiresAt": nil, "lastUsedAt": nil,
		"monthlyTokenLimit": nil, "tokensThisMonth": nil})
	s.Fixed("aiApiKeys", []map[string]any{shop, free})
	s.Handle("createAiApiKey", func(v map[string]any) (any, *Error) {
		return map[string]any{"secret": "test-inference-key", "apiKey": with(free, input(v))}, nil
	})
	s.Handle("setAiApiKeyTokenLimit", func(v map[string]any) (any, *Error) {
		return with(shop, map[string]any{"monthlyTokenLimit": v["limit"]}), nil
	})
	s.Fixed("revokeAiApiKey", true)
	limits := []map[string]any{{"model": "small-model:latest", "limit": 200000, "used": 50000}, {"model": "large-model:latest", "limit": 0, "used": 10}}
	s.Fixed("aiModelTokenLimits", limits)
	s.Fixed("setAiModelTokenLimit", limits)

	pending := map[string]any{"id": "qc-2", "name": "queues", "limitBefore": 60, "used": 2, "requestedLimit": 100, "grantedLimit": nil, "reason": "one queue per shop",
		"status": "PENDING", "requestedBy": "ada", "createdAt": created, "decidedAt": nil, "decisionNote": nil}
	s.Fixed("quotaChangeRequests", []map[string]any{pending, with(pending, map[string]any{"id": "qc-1", "name": "vcpu", "limitBefore": 8, "requestedLimit": 64,
		"grantedLimit": 16, "reason": "more builds", "status": "APPROVED", "decidedAt": created, "decisionNote": "16 for now"})})
	s.Fixed("quotaChangePreview", map[string]any{"outcome": "AUTOMATIC", "problem": nil})
	s.Handle("requestQuotaChange", func(v map[string]any) (any, *Error) {
		in := input(v)
		out := with(pending, map[string]any{"id": "qc-3", "name": in["name"], "requestedLimit": in["limit"], "reason": in["reason"]})
		if limit, _ := in["limit"].(float64); limit <= 40 {
			out["status"], out["grantedLimit"] = "AUTO_APPROVED", limit
		}
		return out, nil
	})
	s.Fixed("withdrawQuotaChange", with(pending, map[string]any{"status": "WITHDRAWN"}))

	// The settings of a bucket keep what is set.
	settings := map[string]any{"name": "media", "versioning": "ENABLED", "publicRead": false, "publicUrl": nil, "lifecycleAvailable": true,
		"lifecycleRules": []any{map[string]any{"prefix": "logs/", "expireAfterDays": 30, "abortUploadsAfterDays": 7}},
		"corsRules":      []any{map[string]any{"allowedOrigins": []string{"https://app.example.com"}, "allowedMethods": []string{"GET", "PUT"}}},
		"objectLock":     map[string]any{"defaultRetentionDays": 14}}
	set := func(edit func(v map[string]any)) Handler {
		return func(v map[string]any) (any, *Error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			edit(v)
			return with(settings, nil), nil
		}
	}
	s.Handle("bucketSettings", set(func(map[string]any) {}))
	s.Handle("setBucketVersioning", set(func(v map[string]any) {
		settings["versioning"] = map[any]string{true: "ENABLED", false: "SUSPENDED"}[v["enabled"]]
	}))
	s.Handle("setBucketPublicRead", set(func(v map[string]any) {
		settings["publicRead"], settings["publicUrl"] = v["public"], "https://s3.example.com/t0a1b2c3d-media/"
	}))
	s.Handle("setBucketLifecycleRules", set(func(v map[string]any) { settings["lifecycleRules"] = v["rules"] }))
	s.Handle("setBucketCorsRules", set(func(v map[string]any) { settings["corsRules"] = v["rules"] }))
	s.Handle("setBucketDefaultRetention", set(func(v map[string]any) { settings["objectLock"] = map[string]any{"defaultRetentionDays": v["days"]} }))

	granted := []any{map[string]any{"name": "media", "access": "READ"}}
	app := map[string]any{"enabled": true, "buckets": granted, "lastUsedAt": created, "sharesVolumesWith": []string{"importer"}}
	workload := map[string]any{"enabled": true, "buckets": granted, "lastUsedAt": nil, "image": "registry.example.com/acme/mails@sha256:0123"}
	for kind, access := range map[string]map[string]any{"App": app, "Worker": workload, "ScheduledJob": workload} {
		s.Fixed(map[string]string{"App": "appIdentity", "Worker": "workerIdentity", "ScheduledJob": "scheduledJobIdentity"}[kind], access)
		s.Fixed("enable"+kind+"Identity", with(access, map[string]any{"buckets": []any{}, "lastUsedAt": nil}))
		s.Handle("set"+kind+"IdentityBuckets", func(v map[string]any) (any, *Error) {
			return with(access, map[string]any{"buckets": v["buckets"]}), nil
		})
		s.Fixed("disable"+kind+"Identity", map[string]any{"enabled": false, "buckets": []any{}, "lastUsedAt": nil})
	}

	revision := func(name string, traffic int, rest map[string]any) map[string]any {
		return with(map[string]any{"name": name, "createdAt": created, "state": "READY", "message": nil, "images": []string{"registry.example.com/acme/web:" + name[len(name)-1:]},
			"trafficPercent": traffic, "latest": false, "missing": []any{}}, rest)
	}
	s.Fixed("appRevisions", map[string]any{"items": []map[string]any{
		revision("web-00008", 0, map[string]any{"state": "FAILED", "message": "The image cannot be pulled"}),
		revision("web-00007", 100, map[string]any{"latest": true}),
		revision("web-00006", 0, map[string]any{"missing": []any{map[string]any{"kind": "SECRET", "name": "db", "key": nil}}}),
		revision("web-00005", 0, nil),
	}})
	s.Handle("setAppTraffic", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		found, ok := s.apps[str(v, "name")]
		if !ok {
			return nil, notFound("App", str(v, "name"))
		}
		found["traffic"] = v["traffic"]
		return found, nil
	})

	s.workerProducts()

	cache := map[string]any{"name": "sessions", "majorVersion": 9, "version": "9.1.5", "memoryMb": 256, "usableMemoryMb": 115, "vcpu": 0.25, "evictionPolicy": "ALLKEYS_LRU",
		"persistent": false, "diskGb": nil, "status": "READY", "statusMessage": "It can be used.", "host": "sessions.tenant.example", "port": 6379, "username": "default",
		"secretName": "sessions-cache", "urlKey": "url", "passwordKey": "password", "createdAt": created}
	kept := with(cache, map[string]any{"name": "carts", "persistent": true, "diskGb": 2, "memoryMb": 512, "usableMemoryMb": 153})
	s.Fixed("caches", map[string]any{"items": []map[string]any{kept, cache}})
	byName := func(v map[string]any) (any, *Error) {
		switch str(v, "name") {
		case "sessions":
			return cache, nil
		case "carts":
			return kept, nil
		}
		return nil, notFound("Cache", str(v, "name"))
	}
	for _, field := range []string{"cache", "restartCache", "rotateCachePassword"} {
		s.Handle(field, byName)
	}
	s.Fixed("cacheMemory", map[string]any{"usedMb": 12.25, "limitMb": 115})
	s.Handle("createCache", echo(with(cache, map[string]any{"status": "STARTING"})))
	s.Handle("updateCache", echo(cache))
	s.Fixed("deleteCache", true)
	s.Fixed("cacheOptions", map[string]any{"available": true, "versions": []map[string]any{{"majorVersion": 9, "version": "9.1.5", "isDefault": true}, {"majorVersion": 8, "version": "8.1.9", "isDefault": false}},
		"sizes": []map[string]any{{"memoryMb": 256, "vcpu": 0.25, "usableMemoryMb": 115, "usableMemoryMbPersistent": 76, "minDiskGb": 1},
			{"memoryMb": 512, "vcpu": 0.25, "usableMemoryMb": 230, "usableMemoryMbPersistent": 153, "minDiskGb": 2}},
		"evictionPolicies": []string{"ALLKEYS_LRU", "NOEVICTION"}, "defaultEvictionPolicy": "ALLKEYS_LRU", "maxDiskGb": 100})

	alert := map[string]any{"id": "ar-1", "name": "web-slow", "kind": "APP", "resourceId": "web", "metric": "LATENCY_P95_SECONDS", "unit": "SECONDS", "threshold": 1.5, "durationMinutes": 10,
		"enabled": true, "channelIds": []string{"ch-1"}, "state": "FIRING", "stateSince": created, "lastValue": 2.25, "lastEvaluatedAt": created, "lastError": nil, "lastFiredAt": created,
		"createdBy": "ada", "createdAt": created, "updatedAt": created}
	s.Fixed("metricAlertRules", []map[string]any{alert, with(alert, map[string]any{"id": "ar-2", "name": "disk-full", "kind": "VOLUME", "resourceId": "uploads", "metric": "DISK_PERCENT",
		"unit": "PERCENT", "threshold": 90, "durationMinutes": 5, "enabled": false, "channelIds": []string{}, "state": "UNKNOWN", "lastValue": nil})})
	s.Handle("createMetricAlertRule", echo(with(alert, map[string]any{"id": "ar-3", "channelIds": []string{}, "state": "UNKNOWN", "lastValue": nil})))
	s.Handle("updateMetricAlertRule", echo(alert))
	s.Fixed("deleteMetricAlertRule", true)
	channel := map[string]any{"id": "ch-1", "name": "ops", "type": "WEBHOOK", "enabled": true, "destination": "https://hooks.example.com", "recipients": []string{}, "hasSecret": true,
		"lastStatus": "FAILED", "lastError": "The receiver answered 500", "lastDeliveredAt": nil, "createdBy": "ada", "createdAt": created, "updatedAt": created}
	s.Fixed("metricAlertChannels", []map[string]any{channel, with(channel, map[string]any{"id": "ch-2", "name": "team", "type": "EMAIL", "destination": nil,
		"recipients": []string{"ada@example.com"}, "hasSecret": false, "lastStatus": "DELIVERED", "lastError": nil})})
	s.Handle("createMetricAlertChannel", func(v map[string]any) (any, *Error) {
		in := input(v)
		return with(channel, map[string]any{"id": "ch-3", "name": in["name"], "type": in["type"], "recipients": in["recipients"], "hasSecret": in["secret"] != nil, "lastStatus": nil, "lastError": nil}), nil
	})
	s.Fixed("testMetricAlertChannel", map[string]any{"id": "n-1"})
	s.Fixed("deleteMetricAlertChannel", true)

	pooler := map[string]any{"type": "RW", "host": "orders-pooler.tenant.example", "port": 5432, "poolMode": "SESSION", "poolSize": 20, "maxClientConnections": 1000, "instances": 2, "readyInstances": 1, "status": "active"}
	s.Fixed("postgresVersions", []map[string]any{{"majorVersion": 18, "version": "18.7", "isDefault": true}, {"majorVersion": 17, "version": "17.11", "isDefault": false}})
	s.Fixed("postgresPooling", map[string]any{"available": true, "instanceVcpu": 0.25, "instanceRamGb": 0.25, "poolers": []map[string]any{pooler,
		with(pooler, map[string]any{"type": "RO", "host": "orders-pooler-ro.tenant.example", "poolMode": "TRANSACTION", "readyInstances": nil, "status": "pending"})}})
	s.Handle("setPostgresPooler", echo(pooler))
	s.Fixed("removePostgresPooler", true)

	files := map[string]any{"id": "ab12cd34", "app": "files", "plan": "team", "slug": "acme-files", "state": "ACTIVE", "health": "READY", "statusMessage": nil, "version": "4.2",
		"url": "https://acme-files.apps.example.com", "customDomains": []string{"files.example.org"}, "adminEmail": "ada@example.com", "storageUsedBytes": 1073741824,
		"storageLimitBytes": 107374182400, "userCount": 7, "createdAt": created, "terminatedAt": nil, "deleteAfter": nil}
	s.Fixed("marketplaceApps", []map[string]any{{"id": "files", "title": "Files", "description": "Files, calendar and contacts", "defaultVersion": "4.2", "selfServiceInstall": true, "backups": false,
		"plans": []map[string]any{{"id": "team", "title": "Team", "storageBytes": 107374182400, "userLimit": 25}, {"id": "large", "title": "Large", "storageBytes": 1099511627776, "userLimit": nil}}}})
	s.Fixed("marketplaceInstances", []map[string]any{files})
	s.Fixed("marketplaceInstance", files)
	s.Handle("installMarketplaceApp", echo(with(files, map[string]any{"id": "ef56ab78", "state": "PROVISIONING", "health": "PROGRESSING"})))
	for _, field := range []string{"changeMarketplaceInstancePlan", "attachMarketplaceInstanceDomain", "detachMarketplaceInstanceDomain", "restoreMarketplaceInstance"} {
		s.Fixed(field, files)
	}
	s.Fixed("terminateMarketplaceInstance", with(files, map[string]any{"state": "TERMINATED", "terminatedAt": created, "deleteAfter": "2026-02-01T03:04:05Z"}))
}

// workerProducts registers workers. They keep their definition, and an update
// replaces the whole of it as on the platform, so that a test sees what one
// has lost.
func (s *Server) workerProducts() {
	worker := func(in map[string]any) map[string]any {
		out := with(map[string]any{"command": []any{}, "args": []any{}, "env": []any{}, "imagePullSecrets": []any{}, "replicas": 1, "healthCheck": nil, "paused": false,
			"status": "RUNNING", "problems": []any{}, "readyReplicas": 1, "restarts": 0, "deleting": false, "createdAt": "2026-01-02T03:04:05Z", "restartedAt": nil}, in)
		if check, ok := out["healthCheck"].(map[string]any); ok {
			out["healthCheck"] = with(map[string]any{"intervalSeconds": 30, "timeoutSeconds": 5, "failureThreshold": 3, "startDelaySeconds": 10}, check)
		}
		return out
	}
	s.workers["mails"] = worker(map[string]any{"name": "mails", "image": "registry.example.com/acme/mails:1.4", "command": []any{"/mails"}, "args": []any{"--consume"},
		"env": []any{map[string]any{"name": "MODE", "value": "fast"}, map[string]any{"name": "EMPTY", "value": ""},
			map[string]any{"name": "AMQP_URL", "value": nil, "secretName": "queue", "secretKey": "uri"}},
		"imagePullSecrets": []any{"images"}, "cpu": 0.5, "memoryMb": 512, "replicas": 2, "readyReplicas": 1, "restarts": 4, "status": "DEGRADED",
		"healthCheck": map[string]any{"command": []any{"/mails", "--check"}, "intervalSeconds": 60, "startDelaySeconds": 0},
		"problems":    []any{map[string]any{"reason": "CRASH_LOOP", "message": "The process keeps ending.", "exitCode": 1, "replicas": 1}}})
	s.Handle("workers", func(map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return map[string]any{"items": sorted(s.workers)}, nil
	})
	change := func(field string, edit func(v, w map[string]any)) {
		s.Handle(field, func(v map[string]any) (any, *Error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			w, ok := s.workers[str(v, "name")]
			if !ok {
				return nil, notFound("Worker", str(v, "name"))
			}
			edit(v, w)
			return with(w, nil), nil
		})
	}
	change("worker", func(_, _ map[string]any) {})
	change("restartWorker", func(_, _ map[string]any) {})
	change("setWorkerPaused", func(v, w map[string]any) {
		w["paused"], w["status"] = v["paused"], map[any]string{true: "PAUSED", false: "STARTING"}[v["paused"]]
	})
	s.Handle("createWorker", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		name, _ := input(v)["name"].(string)
		s.workers[name] = worker(input(v))
		return s.workers[name], nil
	})
	s.Handle("updateWorker", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		name, _ := input(v)["name"].(string)
		before, ok := s.workers[name]
		if !ok {
			return nil, notFound("Worker", name)
		}
		s.workers[name] = worker(with(map[string]any{"paused": before["paused"], "status": before["status"]}, input(v)))
		return s.workers[name], nil
	})
	s.Handle("deleteWorker", func(v map[string]any) (any, *Error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.workers, str(v, "name"))
		return true, nil
	})
	s.Fixed("workerLogs", map[string]any{"truncated": false, "lines": []map[string]any{
		{"timestamp": "2026-01-02T03:04:06Z", "pod": "mails-x", "container": "worker", "message": "waiting for messages"},
	}})
}

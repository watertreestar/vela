# Test-only access through an SSH tunnel using the same local port.
external_url 'http://localhost:18929'
nginx['listen_port'] = 80
nginx['listen_https'] = false
letsencrypt['enable'] = false

puma['worker_processes'] = 0
puma['min_threads'] = 1
puma['max_threads'] = 4
sidekiq['concurrency'] = 5
postgresql['shared_buffers'] = '128MB'
postgresql['max_worker_processes'] = 4

gitlab_rails['env'] = {
  'MALLOC_CONF' => 'dirty_decay_ms:1000,muzzy_decay_ms:1000'
}
gitaly['configuration'] = {
  concurrency: [
    { 'rpc' => '/gitaly.SmartHTTPService/PostReceivePack', 'max_per_repo' => 2 },
    { 'rpc' => '/gitaly.SSHService/SSHUploadPack', 'max_per_repo' => 2 }
  ]
}
gitaly['env'] = {
  'MALLOC_CONF' => 'dirty_decay_ms:1000,muzzy_decay_ms:1000',
  'GITALY_COMMAND_SPAWN_MAX_PARALLEL' => '2'
}

prometheus_monitoring['enable'] = false
prometheus['enable'] = false
alertmanager['enable'] = false
node_exporter['enable'] = false
redis_exporter['enable'] = false
postgres_exporter['enable'] = false
gitlab_exporter['enable'] = false
gitlab_kas['enable'] = false
puma['exporter_enabled'] = false
sidekiq['metrics_enabled'] = false

registry['enable'] = false
gitlab_rails['registry_enabled'] = false
gitlab_pages['enable'] = false
mattermost['enable'] = false
gitlab_rails['lfs_enabled'] = false
gitlab_rails['smtp_enable'] = false
gitlab_rails['gitlab_email_enabled'] = false
gitlab_rails['usage_ping_enabled'] = false
logrotate['rotate'] = 3
logrotate['size'] = '10M'

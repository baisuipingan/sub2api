UPDATE audit_logs
SET request_body = '<private request body omitted>'
WHERE (method, path) IN (
    ('POST', '/api/v1/announcements/read-all'),
    ('POST', '/api/v1/tickets'),
    ('POST', '/api/v1/tickets/:id/messages'),
    ('POST', '/api/v1/admin/tickets/:id/messages'),
    ('POST', '/api/v1/workbench/chat/conversations'),
    ('PATCH', '/api/v1/workbench/chat/conversations/:conversation'),
    ('POST', '/api/v1/workbench/chat/conversations/:conversation/runs'),
    ('POST', '/api/v1/workbench/chat/runs/:id/input'),
    ('POST', '/api/v1/workbench/chat/resources'),
    ('POST', '/api/v1/admin/workbench/office-nodes'),
    ('PUT', '/api/v1/admin/workbench/office-nodes/:id'),
    ('POST', '/api/v1/admin/hahacode/search/test')
) AND request_body NOT IN ('', '<private request body omitted>');

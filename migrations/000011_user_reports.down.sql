DELETE FROM role_permissions WHERE permission IN ('reports.view', 'reports.manage');
DROP TABLE IF EXISTS user_reports;

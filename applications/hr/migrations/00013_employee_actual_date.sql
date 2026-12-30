-- Directory imports establish employment without asserting a date of arrival.
-- Existing dates are preserved. Onboarding and workbook imports still require one.
ALTER TABLE hr_employees ALTER COLUMN actual_date DROP NOT NULL;

import { test, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import i18n from '../i18n/config';
import GenderField from './GenderField';

afterEach(cleanup);

function typeGender(text: string) {
  const onChange = vi.fn();
  render(
    <I18nextProvider i18n={i18n}>
      <GenderField label="Gender" value="" onChange={onChange} />
    </I18nextProvider>
  );
  fireEvent.change(screen.getByLabelText('Gender'), { target: { value: text } });
  return onChange;
}

test('a built-in gender is stored as its key, however it is typed', () => {
  expect(typeGender(' female ')).toHaveBeenLastCalledWith('female');
});

test('own wording is stored as typed', () => {
  expect(typeGender('Non-binary')).toHaveBeenLastCalledWith('Non-binary');
});

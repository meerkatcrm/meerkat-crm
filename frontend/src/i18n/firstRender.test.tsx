import { Suspense } from 'react';
import { test, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { useTranslation } from 'react-i18next';
import en from './locales/en.json';
import de from './locales/de.json';

function Title() {
  const { t } = useTranslation();
  return <h1>{t('login.title')}</h1>;
}

// Its own file: the stored language has to be there before the config is first imported.
test('a German user never sees English while the German file loads', async () => {
  localStorage.setItem('i18nextLng', 'de');
  await import('./config');

  render(
    <Suspense fallback={<p>loading</p>}>
      <Title />
    </Suspense>
  );

  // React waits for the language file: nothing is shown in English meanwhile.
  expect(screen.getByText('loading')).toBeInTheDocument();
  expect(screen.queryByText(en.login.title)).not.toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: de.login.title })).toBeInTheDocument();
});

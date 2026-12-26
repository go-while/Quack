try {
  const theme = localStorage.getItem('quack-theme')
  if (['monokai', 'nord', 'daylight'].includes(theme)) document.documentElement.dataset.theme = theme
} catch {}

const copy = document.querySelector('.copy')
if (copy) {
  const [field, button] = copy.children
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(field.value)
      button.textContent = 'Copied'
    } catch {
      field.select()
      button.textContent = 'Select and copy'
    }
  }
}

const list = document.querySelector('.cards')
if (list) {
  const [query, category, sort] = document.querySelector('.filters').children
  const status = document.querySelector('[role=status]')
  const cards = [...list.children].map(card => ({
    card, text: (card.dataset.id + ' ' + card.textContent).toLowerCase(),
    categories: [...card.querySelectorAll('.category')].map(el => el.textContent)
  }))
  function filter() {
    const words = query.value.toLowerCase().trim().split(/\s+/)
    let count = 0
    for (const {card, text, categories} of cards) {
      card.hidden = (category.value && !categories.includes(category.value)) || !words.every(word => text.includes(word))
      if (!card.hidden) count++
    }
    status.textContent = count ? count + (count === 1 ? ' result' : ' results') : 'No matching extensions'
  }
  function order() {
    cards.sort(({card: {dataset: a}}, {card: {dataset: b}}) => {
      const by = sort.value === 'Stars' ? b.stars - a.stars : sort.value === 'Author' ? a.author.localeCompare(b.author) : 0
      return by || a.name.localeCompare(b.name) || a.id.localeCompare(b.id)
    })
    list.replaceChildren(...cards.map(item => item.card))
  }
  query.oninput = category.onchange = filter
  sort.onchange = order
  filter()
  order()
}
